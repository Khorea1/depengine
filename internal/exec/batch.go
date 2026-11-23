package exec

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

type batchCandidate struct {
	toolName     string
	tool         *config.Tool
	method       *config.MethodCandidate
	resolvedPlan *plan.ResolvedInstallPlan
}

func (ex *Executor) identifyBatchCandidates(ctx context.Context, rc *runContext, level []string) (candidates []batchCandidate, remaining []string, resolutions map[string]*candidateResolutionSeed) {
	remaining = make([]string, 0, len(level))
	resolutions = make(map[string]*candidateResolutionSeed)
	for _, toolName := range level {
		tool, ok := rc.schema.Tools[toolName]
		if !ok {
			continue
		}
		toolCtx := omitToolSecretEnvironment(ctx, tool)
		if len(tool.Methods) == 0 {
			remaining = append(remaining, toolName)
			continue
		}

		foundNative := false
		for _, method := range rc.selectedMethods(tool) {
			if method.When != nil && !method.When.Match(ex.facts) {
				continue
			}
			specialized, skipStatus, specErr := ex.specializeMethodForHost(method)
			if specErr != nil {
				// Like capability mismatches below: defer to the serial
				// path, which records the terminal ambiguity failure.
				break
			}
			if skipStatus != "" {
				continue
			}
			method = specialized
			planIntent, mismatch := candidatePlanIntent(tool, method)
			planIntent = ex.hostResolvedPlanIntent(method, planIntent, rc.clan)
			if mismatch != "" {
				// Batch is only an optimization. A candidate rejected by the static
				// planning boundary must fall back to the serial path, which records
				// the capability failure and may try later methods in order.
				break
			}
			adapter := ex.LookupAdapter(method.Kind)
			if adapter == nil || !adapter.Available(toolCtx, ex.probeRunner(toolName, method.Kind)) {
				continue
			}
			if method.Kind != "native" && !native.IsNativeManagerName(method.Kind) {
				break
			}
			if len(method.Requires) > 0 || len(method.Sources) > 0 {
				break
			}
			if !native.IsBatchCapable(rc.clan) {
				break
			}

			// Batch planning crosses the same read-only resolution boundary as
			// serial execution. Preserve the result for any later serial fallback
			// so a dynamic release/tag/asset lookup is never repeated.
			resolvedPlan, resolveErr := ex.resolveCandidatePlan(toolCtx, tool, method, adapter, planIntent, method.Kind)
			resolution := &candidateResolutionSeed{method: method, resolved: resolvedPlan, err: resolveErr}
			if resolveErr != nil {
				resolutions[toolName] = resolution
				break
			}
			if resolvedPlan == nil || resolvedPlan.Identity.Package == "" || !validBatchPkgName(resolvedPlan.Identity.Package) {
				resolutions[toolName] = resolution
				break
			}
			if err := adapter.CheckHostCompatibility(tool, method, resolvedPlan, ex.facts, rc.clan); err != nil {
				resolutions[toolName] = resolution
				break
			}
			// An externally observed target cannot be upgraded or reinstalled
			// by the batch shortcut. The serial path can explain the conflict.
			if tracked, ok := rc.trackedTools[toolName]; ok && tracked.ObservedOnly {
				resolutions[toolName] = resolution
				break
			}
			// The batch shortcut must not bypass the serial method-identity
			// guard, including its already-installed verification shortcut.
			if rc.trackedMethodConflict(toolName, method) != "" {
				resolutions[toolName] = resolution
				break // leave the tool for the serial path's terminal diagnostic
			}
			// The batch shortcut must not install over a package another tracked
			// tool records; the serial path reports the shared-target diagnostic.
			if rc.declaredSharedPackageConflict(toolName, method, resolvedPlan) != "" {
				resolutions[toolName] = resolution
				break
			}
			// Nor may it change a package another live state root tracks at an
			// unproven version. Leave the candidate to the serial path, which
			// owns the cross-state diagnostic and the registry warning.
			if detail, conflictErr := crossStateMutationConflict(toolName, method.Kind, crossStatePackage(resolvedPlan, method), crossStateVersion(resolvedPlan, method)); conflictErr != nil || detail != "" {
				resolutions[toolName] = resolution
				break
			}
			verification, ok := ex.batchPresence(toolCtx, tool, method, resolvedPlan)
			if !ok {
				// A failed or broken V2 observation is not evidence that the
				// package is absent. Leave the candidate to the serial path,
				// which records the probe failure using normal method semantics.
				resolutions[toolName] = resolution
				break
			}
			if verification.State == plan.StateSatisfied {
				ex.recordToolResult(toolCtx, rc, &ToolResult{
					Tool: toolName, Status: StatusAlready, Method: displayMethodKind(method),
					MethodKind: method.Kind, Config: method.Config, PlanIntent: resolvedPlan,
				})
				foundNative = true
				break
			}
			if verification.State != plan.StateAbsent {
				resolutions[toolName] = resolution
				break
			}
			// A batch commit cannot provide a per-candidate before-transition
			// boundary. Keep candidates with install pre-hooks on the serial
			// pipeline; post-hooks remain safe after per-tool verification.
			beforeHooks, hookErr := resolvedPlan.HookSchedule(plan.TransitionInstall, plan.HookBefore)
			if hookErr != nil || len(beforeHooks) > 0 {
				resolutions[toolName] = resolution
				break
			}
			if !checkAvailable(toolCtx, ex.probeRunner(toolName, method.Kind), adapter, tool, method) {
				resolutions[toolName] = resolution
				break
			}
			candidates = append(candidates, batchCandidate{toolName: toolName, tool: tool, method: method, resolvedPlan: resolvedPlan})
			foundNative = true
			break
		}
		if !foundNative {
			remaining = append(remaining, toolName)
		}
	}
	return candidates, remaining, resolutions
}

// batchPresence observes the target projected from the resolved plan and
// reconciles its identity. Failed, broken, or invalid observations fall back
// to serial execution.
func (ex *Executor) batchPresence(ctx context.Context, tool *config.Tool, method *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) (plan.VerificationResult, bool) {
	verification, err := ex.VerifyResolvedCandidate(ctx, tool, method, resolved)
	if err != nil {
		return plan.VerificationResult{}, false
	}
	return verification, true
}

func displayMethodKind(method *config.MethodCandidate) string {
	if method != nil && method.Label != "" {
		return method.Label
	}
	if method == nil {
		return ""
	}
	return method.Kind
}

type providerNamer interface {
	ProviderName() string
}

func (ex *Executor) providerForMethodKind(kind, nativeManagerName string) string {
	if kind == "native" {
		return nativeManagerName
	}
	if adapter := ex.LookupAdapter(kind); adapter != nil {
		if named, ok := adapter.(providerNamer); ok {
			if provider := strings.TrimSpace(named.ProviderName()); provider != "" {
				return provider
			}
		}
	}
	if native.IsNativeManagerName(kind) || methodkind.IsKnownKind(kind) {
		return kind
	}
	return ""
}

func (ex *Executor) hostResolvedPlanIntent(method *config.MethodCandidate, intent *plan.ResolvedInstallPlan, clan string) *plan.ResolvedInstallPlan {
	if intent == nil || method == nil {
		return intent
	}
	if method.Kind != "native" && !native.IsNativeManagerName(method.Kind) {
		return intent
	}
	resolved := *intent
	resolved.Identity = intent.Identity
	if pkg := pkgFromConfig(method, clan); pkg != "" {
		resolved.Identity.Package = pkg
	}
	return &resolved
}

var pkgNameRegexp = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+-_]*$`)

func validBatchPkgName(name string) bool {
	return pkgNameRegexp.MatchString(name)
}

type batchInstallOutcome uint8

const (
	batchNotStarted batchInstallOutcome = iota
	batchSucceeded
	batchEffectsUnknown
)

// batchNativeInstall distinguishes an optimization that never ran from one
// whose native manager returned an error after it may have changed the host.
// Retrying a failed batch per-tool can produce duplicate/partial installs.
func (ex *Executor) batchNativeInstall(ctx context.Context, rc *runContext, candidates []batchCandidate) (batchInstallOutcome, string) {
	// A one-package "batch" is the same mutation the serial fallback would
	// perform. Avoid executing it twice when the package manager times out or
	// otherwise fails.
	if len(candidates) < 2 {
		return batchNotStarted, ""
	}

	pkgs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.resolvedPlan == nil || candidate.resolvedPlan.Identity.Package == "" || !validBatchPkgName(candidate.resolvedPlan.Identity.Package) {
			return batchNotStarted, ""
		}
		pkgs = append(pkgs, candidate.resolvedPlan.Identity.Package)
	}
	cmd := native.BuildBatchInstallCmd(rc.clan, pkgs)
	if cmd == nil {
		return batchNotStarted, ""
	}

	timeout := ex.methodTimeout * time.Duration(max(1, len(pkgs)))
	if ex.batchTimeout > 0 {
		timeout = ex.batchTimeout
	}
	timeoutCause := errMethodTimeout
	if ex.toolTimeout > 0 && timeout >= ex.toolTimeout {
		timeout = ex.toolTimeout
		timeoutCause = errToolTimeout
	}
	batchCtx, cancel := context.WithTimeoutCause(ctx, timeout, timeoutCause)
	defer cancel()

	runner := ex.mutationRunner("batch", "native")
	ex.outputf("  ⚡  batch installing %d packages via %s (1 elevation)\n", len(pkgs), rc.nativeManagerName)
	ex.logDebug(ctx, "batch", "clan", rc.clan, "packages", strings.Join(pkgs, " "), "status", "started")
	result := runner.Run(batchCtx, cmd[0], cmd[1:]...)
	if result.Err != nil {
		result.Err = methodTimeoutError(context.Cause(batchCtx), ex.toolTimeout, timeout, result.Err)
	}
	if result.Err != nil || result.ExitCode != 0 {
		ex.outputf("  ⚡  batch install failed (%s); effects unknown, per-tool retry blocked\n", formatBatchError(result))
		ex.logWarn(ctx, "batch", "clan", rc.clan, "packages", strings.Join(pkgs, " "), "status", "failed", "error", result.Err, "exit_code", result.ExitCode)
		return batchEffectsUnknown, formatBatchError(result)
	}
	ex.logDebug(ctx, "batch", "clan", rc.clan, "packages", strings.Join(pkgs, " "), "status", "succeeded")
	return batchSucceeded, ""
}

func formatBatchError(result run.Result) string {
	if result.Err != nil {
		return result.Err.Error()
	}
	return fmt.Sprintf("exit code %d", result.ExitCode)
}
