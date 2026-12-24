package exec

import (
	"context"
	"errors"
	"fmt"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
)

// ErrToolNotApplicable reports that every method declared for a tool was
// excluded by its own target conditions (when, capability, or distribution).
// This is distinct from a host that is merely
// not ready to install the tool (missing adapter, unresolvable selector): those
// remain hard failures. Callers use this to omit the tool from a lock
// projection instead of aborting the whole resolution.
var ErrToolNotApplicable = errors.New("no method applies to this target")

// IntegrityMaterializer is implemented by adapters whose plan resolution can
// leave a deferred artifact checksum that only published metadata can resolve.
// Lock projection requires the concrete value, so lock generation asks the
// selected adapter to materialize it.
type IntegrityMaterializer interface {
	MaterializeIntegrity(context.Context, run.Runner, *config.MethodCandidate, *plan.ResolvedInstallPlan) error
}

// MaterializeIntegrity lets the lock generator fill a deferred checksum on an
// already-resolved plan. It is a no-op for adapters that always resolve
// concrete integrity and for plans that already carry one, so a checksum
// carried forward from a previous projection is never re-fetched.
func (ex *Executor) MaterializeIntegrity(ctx context.Context, method *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if method == nil || resolved == nil {
		return nil
	}
	materializer, ok := ex.LookupAdapter(method.Kind).(IntegrityMaterializer)
	if !ok {
		return nil
	}
	return materializer.MaterializeIntegrity(ctx, ex.rn, method, resolved)
}

// ResolvedCandidate identifies the exact configured method selected for a
// canonical resolved plan. Method is the effective candidate pointer
// (specialized when distributions apply), including its label when multiple
// candidates share a kind.
type ResolvedCandidate struct {
	Method *config.MethodCandidate
	Plan   plan.ResolvedInstallPlan
}

type candidateSelection struct {
	intent   *plan.ResolvedInstallPlan
	resolved *plan.ResolvedInstallPlan
	adapter  AdapterV2
	method   *config.MethodCandidate
	status   string
	// reason is the stable ReasonCode class of err, independent of its text.
	reason string
	err    error
}

// resolveCandidateForSelection contains the static and plan-resolution gates
// shared by lock resolution and ExplainTool. Skippable candidate failures are
// returned as a status/error pair so each caller can project its own contract.
// The returned method is the specialized effective candidate; ambiguity is a
// terminal manifest error, never a silent fallback.
func (ex *Executor) staticCandidateSelection(tool *config.Tool, method *config.MethodCandidate, clan string) candidateSelection {
	intent, mismatch := candidatePlanIntent(tool, method)
	intent = ex.hostResolvedPlanIntent(method, intent, clan)
	if mismatch != "" {
		return candidateSelection{intent: intent, method: method, status: "skip_capability", reason: ReasonCapabilityMismatch, err: fmt.Errorf("%s", mismatch)}
	}
	if method.When != nil && !method.When.Match(ex.facts) && !method.When.NeedsAndroid(ex.facts) {
		return candidateSelection{intent: intent, method: method, status: "skip_when", reason: ReasonWhenNotMatched, err: fmt.Errorf("when condition not met: %s", method.When.Mismatch(ex.facts))}
	}
	specialized, skipStatus, specErr := ex.specializeMethodForHost(method)
	if specErr != nil {
		return candidateSelection{intent: intent, method: method, status: "failed", reason: ReasonSpecializationFailed, err: specErr}
	}
	if skipStatus != "" {
		return candidateSelection{intent: intent, method: method, status: skipStatus, reason: ReasonNoDistribution, err: fmt.Errorf("no distribution matches this host")}
	}
	if specialized != method {
		method = specialized
		intent, mismatch = candidatePlanIntent(tool, method)
		intent = ex.hostResolvedPlanIntent(method, intent, clan)
		if mismatch != "" {
			return candidateSelection{intent: intent, method: method, status: "skip_capability", reason: ReasonCapabilityMismatch, err: fmt.Errorf("%s", mismatch)}
		}
	}
	return candidateSelection{intent: intent, method: method}
}

// A target exclusion still allows later candidates to provide a fallback.
func (s candidateSelection) excludedByTarget() bool {
	switch s.status {
	case "skip_when", "skip_capability", "skip_no_distribution":
		return true
	}
	return false
}

// terminal reports whether this selection failure aborts the tool: install
// stops here and no later candidate is reachable in the same invocation.
// Every consumer that walks candidates in install order (install, check,
// why/graph selection, housekeeping) must stop at the first terminal
// selection instead of announcing or preparing an unreachable fallback.
func (s candidateSelection) terminal() bool {
	return s.err != nil && !s.excludedByTarget()
}

// reachableCandidateSelections returns the applicable static selections in
// install order, stopping at the first terminal selection: candidates after
// it are unreachable in this invocation, so housekeeping must not prepare
// for them (native index sync, elevation prompt) and no consumer may treat
// them as a fallback. Target exclusions are skipped and do not stop the
// walk. Callers pass the ordered methods of their own selection context
// (run context order for install housekeeping, executor order elsewhere).
func (ex *Executor) reachableCandidateSelections(tool *config.Tool, methods []*config.MethodCandidate, clan string) []candidateSelection {
	var reachable []candidateSelection
	for _, method := range methods {
		selection := ex.staticCandidateSelection(tool, method, clan)
		if selection.terminal() {
			break
		}
		if selection.err == nil {
			reachable = append(reachable, selection)
		}
	}
	return reachable
}

// emptySelectionReason names why a tool selected zero candidates. A
// present empty closed order is the deliberate no_strategy declaration;
// any other empty selection (e.g. method_only matching nothing) keeps
// the candidate_order class.
func emptySelectionReason(tool *config.Tool) string {
	if tool.DeclaresNoStrategy() {
		return ReasonNoStrategy
	}
	return ReasonCandidateOrder
}

func emptySelectionError(tool *config.Tool) error {
	if tool.DeclaresNoStrategy() {
		return fmt.Errorf("%s: no strategy declared (empty candidate_order)", ReasonNoStrategy)
	}
	return fmt.Errorf("%s: no applicable method candidate", ReasonCandidateOrder)
}

// TargetDecision summarizes the static prefix before the first applicable
// candidate. Runtime availability remains the responsibility of the caller
// that probes and attempts that candidate.
type TargetDecision struct {
	Applies bool
	Reasons []string
	Err     error
}

func (ex *Executor) TargetDecision(tool *config.Tool, clan string) TargetDecision {
	var d TargetDecision
	if err := tool.CandidateOrderError(); err != nil {
		d.Err = fmt.Errorf("invalid_candidate_order: %w", err)
		d.Reasons = []string{"invalid_candidate_order"}
		return d
	}
	methods := ex.SelectedMethods(tool, clan)
	if len(methods) == 0 && (len(tool.Methods) != 0 || tool.DeclaresNoStrategy()) {
		d.Err = emptySelectionError(tool)
		d.Reasons = []string{emptySelectionReason(tool)}
		return d
	}
	d.Applies = len(tool.Methods) == 0 && !tool.DeclaresNoStrategy()
	for _, method := range methods {
		selection := ex.staticCandidateSelection(tool, method, clan)
		if selection.reason != "" {
			d.Reasons = append(d.Reasons, selection.reason)
		}
		if selection.excludedByTarget() {
			continue
		}
		if selection.terminal() {
			d.Err = selection.diagnostic()
			return d
		}
		d.Applies = true
		break
	}
	return d
}

func (s candidateSelection) diagnostic() error {
	return fmt.Errorf("%s: %w", s.reason, s.err)
}

// LockToolApplies reports whether selected candidates require lock coverage.
func (ex *Executor) LockToolApplies(tool *config.Tool, clan string) (bool, error) {
	d := ex.TargetDecision(tool, clan)
	return d.Applies, d.Err
}

// StaticLockCandidate returns the first statically applicable candidate for a
// tool and its unresolved intent plan, in executor order. Unlike
// ResolveLockCandidate it performs no adapter availability probe, no source
// probe and no mutable-selector resolution: it answers only which candidate
// the current declaration selects for this target and what that declaration
// literally requests. Repin uses it to prove a declaration change does not
// contradict an existing pin without re-resolving the pin itself. Because
// availability is not probed, a pinned fallback behind a statically
// applicable but unavailable candidate is reported as a different selection;
// callers must fail closed rather than guess.
func (ex *Executor) StaticLockCandidate(tool *config.Tool, clan string) (ResolvedCandidate, error) {
	if tool == nil {
		return ResolvedCandidate{}, fmt.Errorf("static lock candidate: nil tool")
	}
	if err := tool.CandidateOrderError(); err != nil {
		return ResolvedCandidate{}, err
	}
	var lastErr error
	for _, method := range ex.SelectedMethods(tool, clan) {
		selection := ex.staticCandidateSelection(tool, method, clan)
		if selection.err != nil {
			if selection.excludedByTarget() {
				if lastErr == nil {
					lastErr = selection.diagnostic()
				}
				continue
			}
			return ResolvedCandidate{}, selection.diagnostic()
		}
		if selection.intent == nil {
			return ResolvedCandidate{}, fmt.Errorf("static lock candidate for %q: method %q has no static intent plan", tool.Name, selection.method.Kind)
		}
		return ResolvedCandidate{Method: selection.method, Plan: selection.intent.Clone()}, nil
	}
	if lastErr != nil {
		return ResolvedCandidate{}, fmt.Errorf("%w: tool %q: %w", ErrToolNotApplicable, tool.Name, lastErr)
	}
	return ResolvedCandidate{}, fmt.Errorf("static lock candidate for %q: %w", tool.Name, emptySelectionError(tool))
}

func (ex *Executor) resolveCandidateForSelection(ctx context.Context, tool *config.Tool, method *config.MethodCandidate, clan string) candidateSelection {
	selection := ex.staticCandidateSelection(tool, method, clan)
	if selection.err != nil {
		return selection
	}
	intent, method := selection.intent, selection.method
	displayKind := method.Kind
	if method.Label != "" {
		displayKind = method.Label
	}
	adapter := ex.LookupAdapter(method.Kind)
	if adapter == nil {
		return candidateSelection{intent: intent, method: method, status: "skip_unavailable", reason: ReasonNoAdapter, err: fmt.Errorf("no adapter registered for kind %q", displayKind)}
	}
	if !adapter.Available(ctx, ex.probeRunner(tool.Name, displayKind)) {
		return candidateSelection{intent: intent, adapter: adapter, method: method, status: "skip_unavailable", reason: ReasonAdapterUnavailable, err: fmt.Errorf("adapter %q not available (binary not on PATH)", displayKind)}
	}
	resolved, err := ex.resolveCandidatePlan(ctx, tool, method, adapter, intent, displayKind)
	if err != nil {
		return candidateSelection{intent: intent, adapter: adapter, method: method, status: "failed", reason: ReasonPlanFailed, err: err}
	}
	if resolved == nil {
		return candidateSelection{intent: intent, adapter: adapter, method: method, status: "failed", reason: ReasonPlanFailed, err: fmt.Errorf("%s: resolver returned no plan", displayKind)}
	}
	if err := adapter.CheckHostCompatibility(tool, method, resolved, ex.facts, clan); err != nil {
		if IsTerminalMethodError(err) {
			return candidateSelection{intent: intent, resolved: resolved, adapter: adapter, method: method, status: "failed", reason: ReasonInvalidDeclaration, err: err}
		}
		return candidateSelection{intent: intent, resolved: resolved, adapter: adapter, method: method, status: "skip_unavailable", reason: ReasonHostIncompatible, err: err}
	}
	return candidateSelection{intent: intent, resolved: resolved, adapter: adapter, method: method}
}

// lockUnavailableReason explains a failed availability probe during lock
// resolution. Unlike install, update never syncs the native package index, so
// a missing candidate may only mean the current cache is stale or empty and
// the package is still installable. Name that limit instead of asserting the
// package does not exist in the repository.
func lockUnavailableReason(displayKind string, method *config.MethodCandidate, clan string) error {
	if methodUsesNativeIndex(method, clan) && native.BuildSyncCmd(clan) != nil {
		return fmt.Errorf("%s: package not found in the current package index; update never syncs the index, so run the package manager's update first", displayKind)
	}
	return fmt.Errorf("%s: package not found in repo/index", displayKind)
}

// ResolveLockCandidate resolves the first candidate suitable for the v2 lock
// in executor order. It performs only adapter/source probes and never runs
// install, remove, lifecycle, prerequisite, or state mutation paths.
func (ex *Executor) ResolveLockCandidate(ctx context.Context, tool *config.Tool, clan string) (ResolvedCandidate, error) {
	if tool == nil {
		return ResolvedCandidate{}, fmt.Errorf("resolve lock candidate: nil tool")
	}
	if err := tool.CandidateOrderError(); err != nil {
		return ResolvedCandidate{}, err
	}
	ctx = omitToolSecretEnvironment(ctx, tool)
	manager := source.NewManagerWithScoopRuntime(ex.rn, true, ex.scoopRuntime)
	var lastErr error
	// applicable records whether any selected method matched the target by
	// declaration. A tool whose every method is excluded by target conditions
	// cannot be installed here at all, which is different from a host that
	// could install it once its environment is ready.
	applicable := false
	for _, method := range ex.SelectedMethods(tool, clan) {
		selection := ex.resolveCandidateForSelection(ctx, tool, method, clan)
		if selection.err != nil {
			if selection.excludedByTarget() {
				if lastErr == nil {
					lastErr = selection.diagnostic()
				}
				continue
			}
			applicable = true
			// Terminal failures abort the lock resolution: falling through
			// to the next method would hide a broken manifest (ambiguous
			// distributions, asset mismatch, invalid selector) behind a
			// silent source switch. Recoverable failures keep historic
			// fallback. Classified centrally, never by error text.
			if IsTerminalMethodError(selection.err) {
				return ResolvedCandidate{}, selection.diagnostic()
			}
			if selection.status == "failed" || lastErr == nil {
				lastErr = selection.diagnostic()
			}
			continue
		}
		applicable = true
		method = selection.method
		resolved := selection.resolved
		configuredSources, err := sourcesForResolvedPlan(method.Sources, resolved)
		if err != nil {
			lastErr = err
			continue
		}
		probe, err := probeCandidateSources(ctx, manager, configuredSources)
		if err != nil {
			lastErr = err
			continue
		}
		displayKind := method.Kind
		if method.Label != "" {
			displayKind = method.Label
		}
		if len(probe.missing) == 0 && !checkAvailable(ctx, ex.probeRunner(tool.Name, displayKind), selection.adapter, tool, method) {
			if err := archIndexError(ctx, ex.probeRunner(tool.Name, displayKind), clan, method); err != nil {
				return ResolvedCandidate{}, err
			}
			if lastErr == nil {
				lastErr = lockUnavailableReason(displayKind, method, clan)
			}
			continue
		}
		if probe.preparationPlan != nil && resolved != nil {
			projected := resolved.Clone()
			projected.Preparation = probe.preparationPlan
			resolved = &projected
		}
		for _, revision := range manager.SourceRevisions() {
			for _, reference := range resolved.Sources {
				if reference.Kind != revision.Kind || reference.Name != revision.Name {
					continue
				}
				if err := resolved.ApplyResolvedSourceRevision(revision.Kind, revision.Name, revision.Revision); err != nil {
					lastErr = err
					resolved = nil
				}
				break
			}
			if resolved == nil {
				break
			}
		}
		if resolved == nil {
			continue
		}
		resolved.LockDelegated = !methodPinsImmutableIdentity(method.Kind)
		return ResolvedCandidate{Method: method, Plan: resolved.Clone()}, nil
	}
	if !applicable && lastErr != nil {
		return ResolvedCandidate{}, fmt.Errorf("%w: tool %q: %w", ErrToolNotApplicable, tool.Name, lastErr)
	}
	if lastErr == nil {
		lastErr = emptySelectionError(tool)
	}
	return ResolvedCandidate{}, fmt.Errorf("resolve lock candidate for %q: %w", tool.Name, lastErr)
}

// methodPinsImmutableIdentity reports whether the method contract promises a
// concrete identity that a lock entry can pin. Methods without that capability
// are delegated: their entry records the declaration and the method keeps
// ownership of version selection.
func methodPinsImmutableIdentity(kind string) bool {
	contract, ok := methodkind.Lookup(kind)
	return ok && contract.Supports(methodkind.CapabilityImmutableLock)
}
