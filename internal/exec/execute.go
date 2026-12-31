package exec

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
	depstate "github.com/Khorea1/depengine/internal/state"
)

// hasApplicableNativeMethod reports whether the schema contains a native
// method that applies to the current system. If none applies, both index sync
// and the upfront elevation prompt can be skipped.
func (ex *Executor) hasApplicableNativeMethod(rc *runContext) bool {
	if rc == nil || rc.schema == nil {
		return false
	}
	for _, tool := range rc.schema.Tools {
		// Only reachable candidates justify housekeeping: a native fallback
		// after a terminal candidate (e.g. an undecidable is_android guard)
		// can never execute, so it must not trigger an index sync or an
		// elevation prompt before install aborts. Target-excluded and
		// capability-ineligible candidates are skipped by the same walk.
		for _, selection := range ex.reachableCandidateSelections(tool, rc.selectedMethods(tool), rc.clan) {
			mc := selection.method
			if mc.Kind == "native" || mc.Kind == rc.clan {
				return true
			}
			// Also check native manager aliases (apt, dnf, pacman, etc.).
			if nm, ok := native.ManagerNameToClan(mc.Kind); ok && nm == rc.clan {
				return true
			}
		}
	}
	return false
}

// needsElevation reports whether any applicable method will need root.
func (ex *Executor) needsElevation(rc *runContext) bool {
	if ex.preparationRecoveryNeedsElevation() {
		return true
	}
	mgr, ok := native.Lookup(rc.clan)
	if ok && mgr.SudoRequired && ex.hasApplicableNativeMethod(rc) {
		return true
	}

	for _, tool := range rc.schema.Tools {
		// Same reachable walk as hasApplicableNativeMethod: sources and
		// adapters of candidates after a terminal selection are unreachable
		// and must not justify an upfront elevation prompt.
		for _, selection := range ex.reachableCandidateSelections(tool, rc.selectedMethods(tool), rc.clan) {
			effective := selection.method
			for _, configuredSource := range effective.Sources {
				if configuredSource.Kind == "apt-ppa" || configuredSource.Kind == "dnf-copr" {
					return true
				}
			}
			adapter := ex.LookupAdapter(effective.Kind)
			requirer, ok := adapter.(ElevationRequirer)
			if ok && requirer.RequiresElevation(tool, effective) {
				return true
			}
		}
	}
	return false
}

var (
	errToolTimeout               = errors.New("tool timeout")
	errMethodTimeout             = errors.New("method timeout")
	errReplacementRemovalTimeout = errors.New("replacement removal timeout")
)

func methodTimeoutError(cause error, toolTimeout, methodTimeout time.Duration, err error) error {
	if errors.Is(err, errReplacementRemovalTimeout) {
		return err
	}
	if errors.Is(cause, errToolTimeout) {
		return fmt.Errorf("tool timeout (%v) exceeded", toolTimeout)
	}
	if errors.Is(cause, errMethodTimeout) {
		return fmt.Errorf("method timeout (%v) exceeded", methodTimeout)
	}
	return err
}

func (ex *Executor) Execute(ctx context.Context, s *config.Schema, clan string) (*ExecReport, error) {
	return ex.execute(ctx, s, clan, "")
}

// ResumeReplacement acknowledges that previous processes have stopped and the
// operator has inspected external effects. Never run the ordinary graph here.
func (ex *Executor) ResumeReplacement(ctx context.Context, s *config.Schema, clan, name string) (*ExecReport, error) {
	if ex.dryRun || ex.schemaPath == "" || name == "" || s == nil || s.Tools[name] == nil {
		return nil, fmt.Errorf("replacement recovery requires a tracked schema tool %q and live state", name)
	}
	return ex.execute(ctx, s, clan, name)
}

func (ex *Executor) execute(ctx context.Context, s *config.Schema, clan, resume string) (*ExecReport, error) {
	for _, tool := range s.Tools {
		if err := tool.CandidateOrderError(); err != nil {
			return nil, err
		}
	}
	start := time.Now()
	rc := ex.newRunContext(ctx, s, clan)
	rc.resumeReplacement = resume
	report := rc.report
	housekeepingCtx := run.WithOmittedEnv(ctx, schemaSecretEnvNames(s)...)

	stop, err := ex.initializeRun(housekeepingCtx, rc)
	if err != nil {
		return nil, err
	}
	if stop != nil {
		defer stop()
	}

	if err := ex.recoverAndRecord(housekeepingCtx, rc); err != nil {
		return nil, err
	}
	if resume != "" {
		report.Duration = time.Since(start)
		return report, nil
	}
	if err := ex.loadTrackedTools(rc); err != nil {
		return nil, err
	}

	var runErr error
	if err := ctx.Err(); err != nil {
		runErr = err
	} else {
		ex.syncNativeIndex(housekeepingCtx, rc)
	}

	levels, err := ex.sortExecutionLevels(ctx, s)
	if err != nil {
		return nil, err
	}

	// Failed tools remain in the run context so dependent tools are blocked.
	for _, level := range levels {
		if runErr != nil {
			break
		}
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		ex.runLevel(rc, level)
		if !ex.dryRun && ex.schemaPath != "" {
			if err := depstate.PublicationFailure(); err != nil {
				runErr = err
				break
			}
		}
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
	}
	if runErr != nil {
		ex.recordCancelledTools(rc, levels)
	}

	finished, finishErr := ex.finishRun(housekeepingCtx, s, report, start)
	if runErr != nil {
		if finishErr != nil {
			return finished, errors.Join(runErr, finishErr)
		}
		return finished, runErr
	}
	return finished, finishErr
}

func (ex *Executor) recordCancelledTools(rc *runContext, levels [][]string) {
	rc.report.mu.Lock()
	recorded := make(map[string]struct{}, len(rc.report.Tools))
	for _, result := range rc.report.Tools {
		recorded[result.Tool] = struct{}{}
	}
	rc.report.mu.Unlock()

	for _, level := range levels {
		for _, name := range level {
			if _, exists := recorded[name]; exists {
				continue
			}
			tool, ok := rc.schema.Tools[name]
			if !ok {
				continue
			}
			result := ToolResult{Tool: name, Status: StatusFailed, Error: "execution cancelled"}
			for _, dependency := range tool.EffectiveRequires(ex.facts) {
				if reason, failed := rc.failed[dependency]; failed {
					result.Error = fmt.Sprintf("requires failed dependency: %s (%s)", dependency, reason)
					break
				}
			}
			if result.Error == "execution cancelled" {
				if len(rc.selectedMethods(tool)) == 0 && len(tool.Methods) == 0 && !tool.DeclaresNoStrategy() {
					result.Status = StatusVirtual
					result.Error = ""
				} else if !ex.allowArbitraryCode && ex.hasDangerousMethod(rc, tool) {
					result.Error = "requires --allow-arbitrary-code (tool has arbitrary code execution capability)"
				}
			}
			if result.Status == StatusFailed {
				rc.failed[name] = result.Error
			}
			recorded[name] = struct{}{}
			ex.recordToolResult(rc.ctx, rc, &result)
		}
	}
}

func (ex *Executor) executeTool(ctx context.Context, rc *runContext, tool *config.Tool) ToolResult {
	return ex.executeToolWithResolution(ctx, rc, tool, nil)
}

func (ex *Executor) executeToolWithResolution(ctx context.Context, rc *runContext, tool *config.Tool, resolution *candidateResolutionSeed) ToolResult {
	ctx = omitToolSecretEnvironment(ctx, tool)
	toolStart := time.Now()
	result := ToolResult{Tool: tool.Name}
	if !ex.dryRun && ex.schemaPath != "" {
		if err := depstate.PublicationFailure(); err != nil {
			result.Status = StatusFailed
			result.Error = err.Error()
			return result
		}
	}
	methods := rc.selectedMethods(tool)
	if len(methods) == 0 {
		if len(tool.Methods) != 0 || tool.DeclaresNoStrategy() {
			result.Status, result.Error = StatusFailed, emptySelectionError(tool).Error()
			result.Methods = []MethodAttempt{{Status: "failed", ReasonCode: emptySelectionReason(tool), Error: result.Error}}
			return result
		}
		result.Status = StatusVirtual
		ex.logDebug(ctx, "tool", "tool", tool.Name, "status", "virtual")
		result.Duration = time.Since(toolStart).String()
		return result
	}

	// Security gate for every arbitrary-code execution surface. Keep this as a
	// defensive duplicate of Execute's phase-1 gate for direct callers.
	if !ex.allowArbitraryCode {
		if ex.hasDangerousMethod(rc, tool) {
			detail := "config includes commands that may execute arbitrary code"
			ex.outputf("  ⚠  %s: %s. Use --allow-arbitrary-code to permit execution.\n", tool.Name, detail)
			ex.logWarn(ctx, "security", "tool", tool.Name, "warning", detail)
			// Defensive duplicate of the PHASE 1 gate in Execute: this path is
			// unreachable from Execute (Phase 1 pre-filters every dangerous
			// tool), but if any future caller reaches executeTool directly,
			// the blocked tool must still count as a failure (exit != 0)
			// rather than silently skipping. StatusFailed is what makes
			// report.Failed>0 and therefore the non-zero exit.
			result.Status = StatusFailed
			result.Error = "requires --allow-arbitrary-code (tool has arbitrary code execution capability)"
			result.Duration = time.Since(toolStart).String()
			ex.logDebug(ctx, "tool", "tool", tool.Name, "status", "blocked_dangerous")
			return result
		}
	}

	// toolTimeout wraps the entire tool execution across all method attempts.
	toolCtx := ctx
	if ex.toolTimeout > 0 {
		var cancel context.CancelFunc
		toolCtx, cancel = context.WithTimeoutCause(ctx, ex.toolTimeout, errToolTimeout)
		defer cancel()
	}

	ex.tryMethodsWithResolution(toolCtx, rc, tool, &result, toolStart, resolution)
	return result
}

// tryMethods iterates through all methods of a tool, trying each in order.
// It modifies result in place — on success the result is terminal; on
// exhaustion it sets the final status from the attempts that were made.
//
// Each candidate flows through the attempt pipeline in order: static
// gating, adapter availability, concrete-plan resolution, replacement safety
// preflight, source preparation and availability, then verification and commit.
// See candidateAttempt and the phase methods in attempt.go.
func (ex *Executor) tryMethods(toolCtx context.Context, rc *runContext, tool *config.Tool, result *ToolResult, toolStart time.Time) {
	ex.tryMethodsWithResolution(toolCtx, rc, tool, result, toolStart, nil)
}

func (ex *Executor) tryMethodsWithResolution(toolCtx context.Context, rc *runContext, tool *config.Tool, result *ToolResult, toolStart time.Time, resolution *candidateResolutionSeed) {
	var lastMethodKind string
	orderedMethods := rc.selectedMethods(tool)
	for _, method := range orderedMethods {
		lastMethodKind = method.Kind
		if ex.recordContextFailure(toolCtx, tool, result, toolStart) {
			return
		}

		var methodResolution *candidateResolutionSeed
		if resolution != nil && resolution.method == method {
			methodResolution = resolution
		}
		if ex.attemptMethod(toolCtx, rc, tool, method, result, toolStart, methodResolution) {
			if result.Status == StatusFailed {
				_ = ex.recordContextFailure(toolCtx, tool, result, toolStart)
			}
			return
		}
		if ex.recordContextFailure(toolCtx, tool, result, toolStart) {
			return
		}
	}

	if ex.recordContextFailure(toolCtx, tool, result, toolStart) {
		return
	}
	ex.finishExhausted(result, lastMethodKind, toolStart)
}

func (ex *Executor) recordContextFailure(ctx context.Context, tool *config.Tool, result *ToolResult, toolStart time.Time) bool {
	if ctx.Err() == nil {
		return false
	}

	result.Status = StatusFailed
	cause := context.Cause(ctx)
	if errors.Is(cause, errToolTimeout) {
		result.Error = fmt.Sprintf("tool timeout (%v) exceeded", ex.toolTimeout)
		ex.logWarn(ctx, "tool", "tool", tool.Name, "status", "timeout", "duration", ex.toolTimeout)
	} else {
		if cause == nil {
			cause = ctx.Err()
		}
		result.Error = "execution cancelled"
		if cause != nil && !errors.Is(cause, context.Canceled) {
			result.Error += ": " + cause.Error()
		}
		ex.logWarn(ctx, "tool", "tool", tool.Name, "status", "cancelled", "error", cause)
	}
	result.Duration = time.Since(toolStart).String()
	return true
}

// attemptMethod runs one method candidate through the attempt pipeline.
// It returns true when the tool result is terminal and tryMethods must
// return, false when the next candidate should be tried.
func (ex *Executor) attemptMethod(toolCtx context.Context, rc *runContext, tool *config.Tool, method *config.MethodCandidate, result *ToolResult, toolStart time.Time, resolution *candidateResolutionSeed) bool {
	ac := &candidateAttempt{
		run:         rc,
		toolCtx:     toolCtx,
		tool:        tool,
		method:      method,
		declared:    method,
		displayKind: displayMethodKind(method),
		attempt:     MethodAttempt{Kind: method.Kind, Label: method.Label},
		toolStart:   toolStart,
		resolution:  resolution,
	}
	for _, phase := range []func(*candidateAttempt, *ToolResult) attemptOutcome{
		ex.gateStaticIntent,
		ex.gateAdapterAvailable,
		ex.pinReachedCandidate,
		ex.resolveConcretePlan,
		ex.gateUnpinnableReplacement,
		ex.selectCandidateForTransition,
		ex.gateAlreadyInstalled,
		ex.runCandidatePreinstall,
		ex.requireMethodPrerequisites,
		ex.installCandidate,
	} {
		switch phase(ac, result) {
		case nextMethod:
			return false
		case finishTool:
			return true
		}
	}
	return false
}

func sourceResourceUses(sources, added []config.Source) ([]plan.ResourceUse, error) {
	created := make(map[plan.ResourceIdentity]struct{}, len(added))
	for i, configured := range added {
		identity, err := source.ResourceIdentity(configured)
		if err != nil {
			return nil, fmt.Errorf("added source %d: %w", i, err)
		}
		created[identity] = struct{}{}
	}
	uses := make([]plan.ResourceUse, 0, len(sources))
	seen := make(map[plan.ResourceIdentity]struct{}, len(sources))
	for i, configured := range sources {
		identity, err := source.ResourceIdentity(configured)
		if err != nil {
			return nil, fmt.Errorf("source %d: %w", i, err)
		}
		if _, duplicate := seen[identity]; duplicate {
			return nil, fmt.Errorf("source %d duplicates resource %q", i, identity.Key)
		}
		seen[identity] = struct{}{}
		_, wasCreated := created[identity]
		uses = append(uses, plan.ResourceUse{Resource: identity, Created: wasCreated})
	}
	return uses, nil
}

func allDependencyEdges(tools map[string]*config.Tool) map[string]*config.Tool {
	out := make(map[string]*config.Tool, len(tools))
	for name, tool := range tools {
		clone := tool.WithGraphDependencies(tool.GraphDependencies())
		seen := make(map[string]bool, len(clone.Requires))
		for _, dep := range clone.Requires {
			seen[dep] = true
		}
		for _, method := range tool.Methods {
			for _, dep := range method.Requires {
				if !seen[dep] {
					clone.Requires = append(clone.Requires, dep)
					seen[dep] = true
				}
			}
		}
		out[name] = clone
	}
	return out
}

func rootTools(tools map[string]*config.Tool) map[string]*config.Tool {
	out := make(map[string]*config.Tool, len(tools))
	queue := make([]string, 0, len(tools))
	for name, tool := range tools {
		if !tool.DependencyOnly {
			queue = append(queue, name)
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, exists := out[name]; exists {
			continue
		}
		tool, exists := tools[name]
		if !exists {
			continue
		}
		out[name] = tool
		queue = append(queue, tool.GraphDependencies()...)
	}
	return out
}

func (ex *Executor) ensureMethodDependencies(ctx context.Context, rc *runContext, owner *config.Tool, method *config.MethodCandidate) ([]plan.ResourceUse, error) {
	uses := make([]plan.ResourceUse, 0, len(method.Requires))
	seen := make(map[plan.ResourceIdentity]struct{}, len(method.Requires))
	for _, name := range method.Requires {
		result, err := ex.executeDependency(ctx, rc, name)
		if err != nil {
			return nil, fmt.Errorf("%s: method %s requires %s: %w", owner.Name, method.Kind, name, err)
		}
		if !dependencySucceeded(result) {
			failure := fmt.Errorf("%s: method %s requires %s: %s", owner.Name, method.Kind, name, result.Error)
			if result.fallbackStopped || result.InstallCommitted {
				return nil, MarkTerminalMethodError(failure)
			}
			return nil, failure
		}
		if result.Status == StatusVirtual {
			continue
		}
		resource, err := plan.PrerequisiteResource(name)
		if err != nil {
			return nil, fmt.Errorf("%s: method %s prerequisite %s: %w", owner.Name, method.Kind, name, err)
		}
		if _, duplicate := seen[resource]; duplicate {
			return nil, fmt.Errorf("%s: method %s declares duplicate prerequisite %s", owner.Name, method.Kind, name)
		}
		seen[resource] = struct{}{}
		uses = append(uses, plan.ResourceUse{
			Resource: resource,
			Created:  result.Status == StatusInstalled,
		})
	}
	return uses, nil
}

func (ex *Executor) executeDependency(ctx context.Context, rc *runContext, name string) (ToolResult, error) {
	// Startup recovery has already reconciled and recorded this exact candidate.
	// A lazy method.requires edge must consume that terminal result rather than
	// probing or installing the dependency a second time.
	if recovered, ok := rc.recoveredCommits[name]; ok {
		return recovered.result(), nil
	}

	rc.dependencyMu.Lock()
	if existing := rc.dependencies[name]; existing != nil {
		rc.dependencyMu.Unlock()
		select {
		case <-ctx.Done():
			return ToolResult{}, ctx.Err()
		case <-existing.done:
			return existing.result, nil
		}
	}
	run := &dependencyRun{done: make(chan struct{})}
	rc.dependencies[name] = run
	rc.dependencyMu.Unlock()

	tool := rc.schema.Tools[name]
	if tool == nil {
		run.result = ToolResult{Tool: name, Status: StatusFailed, Error: "dependency is not defined"}
	} else {
		blocked := false
		for _, dependency := range tool.EffectiveRequires(ex.facts) {
			result, err := ex.executeDependency(ctx, rc, dependency)
			if err != nil || !dependencySucceeded(result) {
				reason := result.Error
				if err != nil {
					reason = err.Error()
				}
				run.result = ToolResult{Tool: name, Status: StatusFailed, Error: fmt.Sprintf("requires failed dependency: %s (%s)", dependency, reason)}
				// Preserve the effect boundary across static edges within a
				// lazy prerequisite, including shared, memoized failures.
				run.result.fallbackStopped = result.fallbackStopped || result.InstallCommitted
				blocked = true
				break
			}
		}
		if !blocked {
			run.result = ex.executeTool(context.WithValue(ctx, lazyDependencyExecutionKey{}, true), rc, tool)
		}
		ex.recordToolResult(ctx, rc, &run.result)
	}
	close(run.done)
	return run.result, nil
}

type lazyDependencyExecutionKey struct{}

func dependencySucceeded(result ToolResult) bool {
	return result.Status == StatusInstalled || result.Status == StatusAlready || result.Status == StatusWouldInstall || result.Status == StatusVirtual
}

// recordedResult returns the last ToolResult recorded for toolName, or nil.
// Callers must invoke it only after the tool's level has finished executing
// (no concurrent writers at that point); the mutex is held defensively.
func recordedResult(report *ExecReport, toolName string) *ToolResult {
	report.mu.Lock()
	defer report.mu.Unlock()
	for i := len(report.Tools) - 1; i >= 0; i-- {
		if report.Tools[i].Tool == toolName {
			return &report.Tools[i]
		}
	}
	return nil
}

// executeLevelParallel runs all tools in a topological level concurrently,
// limiting concurrency to ex.maxJobs. Results are collected thread-safely
// via recordToolResult.
func (ex *Executor) executeLevelParallel(ctx context.Context, rc *runContext, level []string, resolutions map[string]*candidateResolutionSeed) {
	toolCh := make(chan string, len(level))
	resultCh := make(chan ToolResult, len(level))

	// Seed the tool channel.
	for _, name := range level {
		toolCh <- name
	}
	close(toolCh)

	// Worker pool: at most maxJobs workers, but cap at level size.
	var wg sync.WaitGroup
	numWorkers := ex.maxJobs
	if numWorkers > len(level) {
		numWorkers = len(level)
	}

	for range numWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				case toolName, ok := <-toolCh:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}
					tool, ok := rc.schema.Tools[toolName]
					if !ok {
						continue
					}
					result := ex.executeToolWithResolution(ctx, rc, tool, resolutions[toolName])
					resultCh <- result
				}
			}
		}()
	}
	wg.Wait()
	close(resultCh)

	// Collect results into a slice, then sort by tool name for deterministic
	// output across executions with --jobs > 1.
	results := make([]ToolResult, 0, len(level))
	for result := range resultCh {
		results = append(results, result)
	}
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Tool < results[j].Tool
	})
	for i := range results {
		ex.recordToolResult(ctx, rc, &results[i])
	}
}

// log emits a structured log entry at the given level, if a logger is set.
func (ex *Executor) log(ctx context.Context, level slog.Level, msg string, attrs ...any) {
	if ex.logger != nil {
		ex.logger.Log(ctx, level, msg, attrs...)
	}
}

func (ex *Executor) logDebug(ctx context.Context, msg string, attrs ...any) {
	ex.log(ctx, slog.LevelDebug, msg, attrs...)
}
func (ex *Executor) logWarn(ctx context.Context, msg string, attrs ...any) {
	ex.log(ctx, slog.LevelWarn, msg, attrs...)
}

// outputf formats user-facing output (status lines, sync messages, etc.).
func (ex *Executor) outputf(format string, args ...any) {
	ex.outputMu.Lock()
	defer ex.outputMu.Unlock()
	if ex.outWriter != nil {
		_, _ = fmt.Fprintf(ex.outWriter, format, args...)
	}
}
