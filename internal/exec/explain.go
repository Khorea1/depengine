package exec

import (
	"context"
	"fmt"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
	depstate "github.com/Khorea1/depengine/internal/state"
)

func explainIntent(method *config.MethodCandidate) map[string]string {
	if method == nil {
		return nil
	}
	// Only declarative identity/target fields are surfaced. Command-bearing
	// fields and arbitrary config are deliberately excluded. Values are still
	// passed through the shared redactor for defensive programmatic callers.
	keys := []string{"pkg", "version", "registry", "git", "branch", "tag", "rev", "channel", "track", "risk", "digest", "source", "remote", "scope", "environment", "prefix", "architecture", "target", "root", "manager"}
	intent := make(map[string]string)
	for _, key := range keys {
		if value, ok := method.Config[key].(string); ok && value != "" {
			intent[key] = run.RedactSensitiveText(value)
		}
	}
	if raw, ok := method.Config["channels"]; ok {
		var channels []string
		switch values := raw.(type) {
		case []string:
			channels = append(channels, values...)
		case []any:
			for _, value := range values {
				if channel, ok := value.(string); ok && channel != "" {
					channels = append(channels, channel)
				}
			}
		}
		if len(channels) > 0 {
			intent["channels"] = run.RedactSensitiveText(strings.Join(channels, ","))
		}
	}
	if len(intent) == 0 {
		return nil
	}
	return intent
}

func declaredCandidateOrdinal(tool *config.Tool, method *config.MethodCandidate) (int, bool) {
	if tool == nil || method == nil {
		return 0, false
	}
	for candidate, declared := range tool.Methods {
		if declared == method || method.DeclaredCandidate == declared {
			return candidate, true
		}
	}
	return 0, false
}

// ExplainTool evaluates all methods for a single tool WITHOUT installing.
// For each method it reports the status and reason: skip_when (when condition
// didn't match), skip_unavailable (no adapter or binary not on PATH),
// skip_policy (excluded by method_only), already_installed (Check passed), or
// would_install (ready to install). Inferred candidates are annotated in Reason.
//
// This is the engine behind `depengine why <tool>`.
func (ex *Executor) ExplainTool(ctx context.Context, tool *config.Tool, clan string) []MethodAttempt {
	return ex.explainTool(ctx, tool, clan, source.NewManagerWithScoopRuntime(ex.rn, true, ex.scoopRuntime), nil)
}

// ExplainToolWithTrackedState annotates read-only decisions with the
// installed method identity. Callers supply a validated state snapshot; this
// method does not load or modify persistent state.
func (ex *Executor) ExplainToolWithTrackedState(ctx context.Context, tool *config.Tool, clan string, tracked *depstate.ToolState) []MethodAttempt {
	var tools map[string]depstate.ToolState
	if tracked != nil {
		tools = map[string]depstate.ToolState{tool.Name: *tracked}
	}
	return ex.explainTool(ctx, tool, clan, source.NewManagerWithScoopRuntime(ex.rn, true, ex.scoopRuntime), tools)
}

// ExplainToolWithTrackedTools annotates read-only decisions with the full
// tracked installation set, so explanations can report a package shared with
// another logical tool exactly as install refuses it. The snapshot is not
// modified and is never treated as ownership evidence.
func (ex *Executor) ExplainToolWithTrackedTools(ctx context.Context, tool *config.Tool, clan string, tools map[string]depstate.ToolState) []MethodAttempt {
	return ex.explainTool(ctx, tool, clan, source.NewManagerWithScoopRuntime(ex.rn, true, ex.scoopRuntime), tools)
}

// ExplainToolWithRecovery annotates a snapshot with its first recovery boundary.
// Install resolves all pending recovery before evaluating any new candidate.
// Do not probe candidates or predict their selection until recovery is complete.
func (ex *Executor) ExplainToolWithRecovery(ctx context.Context, tool *config.Tool, clan string, tools map[string]depstate.ToolState, recovery []RecoveryFinding) []MethodAttempt {
	if err := tool.CandidateOrderError(); err != nil {
		return []MethodAttempt{{Status: "failed", ReasonCode: "invalid_candidate_order", Error: err.Error()}}
	}
	if len(recovery) != 0 && len(tool.Methods) != 0 && !tool.DeclaresNoStrategy() {
		return blockedByRecovery(tool, ex.SelectedMethods(tool, clan), recovery[0])
	}
	return ex.ExplainToolWithTrackedTools(ctx, tool, clan, tools)
}

// ExplainToolWithSourceRevisions returns attempts and credential-free Git HEAD
// observations from this read-only explanation, without retaining them on ex.
func (ex *Executor) ExplainToolWithSourceRevisions(ctx context.Context, tool *config.Tool, clan string) ([]MethodAttempt, []source.SourceRevision) {
	manager := source.NewManagerWithScoopRuntime(ex.rn, true, ex.scoopRuntime)
	attempts := ex.explainTool(ctx, tool, clan, manager, nil)
	return attempts, manager.SourceRevisions()
}

// terminal reports whether this attempt is a failure install aborts on, so
// no later candidate is reachable. Classification is by ReasonCode, the
// stable contract, never by Error text.
func (a MethodAttempt) terminal() bool {
	return a.Status == "failed" && IsTerminalReasonCode(a.ReasonCode)
}

// IsTerminalReasonCode reports whether a failed attempt with this reason
// code aborts the tool, so no later candidate is reachable. Codes that
// cover both terminal and recoverable failures (plan_resolution_failed)
// are excluded: ExplainTool marks the fallbacks after a terminal instance
// blocked_by_terminal, which is the authoritative signal there.
func IsTerminalReasonCode(code string) bool {
	switch code {
	case ReasonSpecializationFailed, ReasonInvalidDeclaration,
		ReasonBlockedByTerminal, ReasonTrackedMethodConflict,
		ReasonSharedDeclaredTarget, ReasonCrossStateConflict,
		ReasonArtifactProvenance, ReasonExternallyObserved,
		ReasonCandidateOrder, ReasonNoStrategy, "invalid_candidate_order":
		return true
	}
	return false
}

// FirstSelectableAttempt returns the first attempt install could select
// (already satisfied or ready to install), stopping at the first terminal
// failure: a fallback after it is unreachable and must never be announced
// as selected, however runnable or satisfied it looks. This is the single
// selection rule shared by why and the resolved graph; ExplainTool already
// marks such fallbacks blocked, and this keeps consumers honest even for
// attempt lists built elsewhere.
func FirstSelectableAttempt(attempts []MethodAttempt) (MethodAttempt, bool) {
	for _, attempt := range attempts {
		if attempt.Status == "would_install" || attempt.Status == "already_installed" {
			return attempt, true
		}
		if attempt.terminal() {
			break
		}
	}
	return MethodAttempt{}, false
}

// blockedByRecovery preserves candidate identity without predicting whether
// the recovery itself will succeed or which candidate will be selected later.
func blockedByRecovery(tool *config.Tool, methods []*config.MethodCandidate, finding RecoveryFinding) []MethodAttempt {
	detail := finding.Message + "; " + finding.Remediation
	out := make([]MethodAttempt, 0, len(methods))
	for _, candidate := range methods {
		ordinal, known := declaredCandidateOrdinal(tool, candidate)
		out = append(out, MethodAttempt{
			Kind:           candidate.Kind,
			Label:          candidate.Label,
			Candidate:      ordinal,
			CandidateKnown: known,
			Status:         "failed",
			ReasonCode:     finding.ReasonCode,
			Error:          detail,
		})
	}
	return out
}

func (ex *Executor) explainTool(ctx context.Context, tool *config.Tool, clan string, manager *source.Manager, trackedTools map[string]depstate.ToolState) []MethodAttempt {
	if err := tool.CandidateOrderError(); err != nil {
		return []MethodAttempt{{Status: "failed", ReasonCode: "invalid_candidate_order", Error: err.Error()}}
	}
	ctx = omitToolSecretEnvironment(ctx, tool)
	var tracked *depstate.ToolState
	if candidate, ok := trackedTools[tool.Name]; ok {
		tracked = &candidate
	}
	orderedMethods := ex.SelectedMethods(tool, clan)
	methods := orderedMethods
	if len(tool.Methods) == 0 {
		if tool.DeclaresNoStrategy() {
			return []MethodAttempt{{Kind: "", Status: "failed", ReasonCode: ReasonNoStrategy, Error: emptySelectionError(tool).Error()}}
		}
		return []MethodAttempt{{Kind: "", Status: "virtual", ReasonCode: ReasonVirtual, Error: "dependency group (no methods declared)"}}
	}
	attempts := make([]MethodAttempt, 0, len(tool.Methods))
	appendAttempt := func(attempt MethodAttempt, method *config.MethodCandidate) {
		if method != nil {
			attempt.Intent = explainIntent(method)
		}
		if method != nil && method.Inferred {
			if attempt.Error != "" {
				attempt.Error += "; "
			}
			attempt.Error += "inferred candidate"
		}
		attempts = append(attempts, attempt)
	}

	// blockedByTerminal records the first terminal method failure in install
	// order. Later candidates can never execute once an earlier one aborts
	// the tool, so a fallback that looks runnable or already satisfied must
	// instead be reported as blocked, never as selectable. Non-selectable
	// factual states (skips, failures) are still reported as observed.
	var blockedByTerminal string
	var blockedByTrackedMethod bool

	for _, method := range methods {
		displayKind := method.Kind
		if method.Label != "" {
			displayKind = method.Label
		}
		candidate, candidateKnown := declaredCandidateOrdinal(tool, method)
		attempt := MethodAttempt{
			Kind:           method.Kind,
			Label:          method.Label,
			Candidate:      candidate,
			CandidateKnown: candidateKnown,
		}
		// Once install would stop on an implicit method switch, no later
		// candidate is selectable in this same invocation.
		if blockedByTrackedMethod {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonBlockedByTerminal
			attempt.Error = "blocked by earlier terminal conflict: " + blockedByTerminal
			appendAttempt(attempt, method)
			continue
		}
		selection := ex.resolveCandidateForSelection(ctx, tool, method, clan)
		attempt.PlanIntent = selection.intent
		if selection.err != nil {
			attempt.Status = selection.status
			attempt.ReasonCode = selection.reason
			attempt.Error = selection.err.Error()
			if blockedByTerminal == "" && IsTerminalMethodError(selection.err) {
				blockedByTerminal = fmt.Sprintf("%s: %s", displayKind, selection.err.Error())
			}
			appendAttempt(attempt, method)
			continue
		}
		// From here on the effective (specialized) candidate drives
		// verification, sources, and display; Kind/Label/ordinal stay those
		// of the declared candidate captured above.
		method = selection.method
		adapter := selection.adapter
		resolvedPlan := selection.resolved
		attempt.PlanIntent = resolvedPlan

		verification, verifyErr := ex.VerifyResolvedCandidate(ctx, tool, method, resolvedPlan)
		if verifyErr != nil {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonVerifyFailed
			attempt.Error = fmt.Sprintf("%s: verify desired state: %s", displayKind, run.RedactSensitiveText(verifyErr.Error()))
			if tracked != nil && tracked.ObservedOnly {
				// Mirror install: an externally observed tool whose desired
				// state cannot be verified is terminal, never a fallback.
				attempt.ReasonCode = ReasonExternallyObserved
				attempt.Error = "external observation is not owned; desired state could not be verified: " + attempt.Error
				blockedByTerminal = attempt.Error
				blockedByTrackedMethod = true
			}
			appendAttempt(attempt, method)
			continue
		}
		if tracked != nil && tracked.ObservedOnly && verification.State != plan.StateSatisfied {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonExternallyObserved
			attempt.Error = "external observation is not owned; inspect and forget the tool before any repair or reinstall"
			blockedByTerminal = attempt.Error
			blockedByTrackedMethod = true
			appendAttempt(attempt, method)
			continue
		}
		// An alternate method that happens to be installed does not prove
		// ownership of the method recorded by depengine.
		if verification.State == plan.StateSatisfied {
			if detail := trackedMethodConflictMessage(tool.Name, method, tracked); detail != "" {
				attempt.Status = "failed"
				attempt.ReasonCode = ReasonTrackedMethodConflict
				attempt.Error = detail
				blockedByTerminal = detail
				blockedByTrackedMethod = true
				appendAttempt(attempt, method)
				continue
			}
			if detail := trackedArtifactConflictMessage(tool.Name, method, resolvedPlan, trackedTools); detail != "" {
				attempt.Status = "failed"
				attempt.ReasonCode = ReasonArtifactProvenance
				attempt.Error = detail
				blockedByTerminal = detail
				blockedByTrackedMethod = true
				appendAttempt(attempt, method)
				continue
			}
		}
		switch verification.State {
		case plan.StateSatisfied:
			if blockedByTerminal != "" {
				// Install aborts at the earlier terminal failure before
				// reaching this candidate, so its satisfied state must not
				// be reported as the selection why/graph would announce.
				attempt.Status = "failed"
				attempt.ReasonCode = ReasonBlockedByTerminal
				attempt.Error = fmt.Sprintf("blocked by terminal error in earlier method: %s; candidate desired state is already satisfied", blockedByTerminal)
				appendAttempt(attempt, method)
				continue
			}
			attempt.Status = "already_installed"
			if tracked != nil && tracked.ObservedOnly {
				attempt.ReasonCode = ReasonExternallyObserved
				attempt.Error = "installed outside depengine; presence is not authorization to upgrade or remove it"
			}
			appendAttempt(attempt, method)
			continue
		case plan.StateAbsent:
			// Continue to source and target availability checks.
		case plan.StateDrifted:
			attempt.Error = verificationDetail(verification)
		case plan.StateUnknown, plan.StateBroken:
			detail := verificationDetail(verification)
			if detail == "" {
				detail = string(verification.State)
			}
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonStateUnresolved
			attempt.Error = fmt.Sprintf("%s: desired state %s: %s", displayKind, verification.State, run.RedactSensitiveText(detail))
			appendAttempt(attempt, method)
			continue
		default:
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonStateUnresolved
			attempt.Error = fmt.Sprintf("%s: invalid verification state %q", displayKind, verification.State)
			appendAttempt(attempt, method)
			continue
		}

		// Mirror the executor's mutating gate: a package another tracked tool
		// records under the same kind and specifier is never installed,
		// upgraded or replaced for this tool. A satisfied target is reported
		// above because it requires no host mutation.
		if detail := sharedPackageConflictMessage(tool.Name, method, resolvedPlan, trackedTools); detail != "" {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonSharedDeclaredTarget
			attempt.Error = detail
			blockedByTerminal = detail
			blockedByTrackedMethod = true
			appendAttempt(attempt, method)
			continue
		}

		// Mirror the executor's cross-state gate before any mutation.
		detail, conflictErr := crossStateMutationConflict(tool.Name, method.Kind, clan, crossStatePackage(resolvedPlan, method), crossStateVersion(resolvedPlan, method))
		if conflictErr != nil {
			detail = conflictErr.Error()
		}
		if detail != "" {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonCrossStateConflict
			attempt.Error = detail
			blockedByTerminal = detail
			blockedByTrackedMethod = true
			appendAttempt(attempt, method)
			continue
		}

		// Source presence is read-only candidate selection, mirroring
		// Execute: a missing declared source makes the repository/index
		// answer inconclusive, so availability is deferred rather than
		// rejecting the candidate on a stale index.
		sources, sourceErr := sourcesForResolvedPlan(method.Sources, resolvedPlan)
		if sourceErr != nil {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonSourceFailed
			attempt.Error = sourceErr.Error()
			appendAttempt(attempt, method)
			continue
		}
		sourceProbe, probeErr := probeCandidateSources(ctx, manager, sources)
		if probeErr != nil {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonSourceProbeFailed
			attempt.Error = probeErr.Error()
			appendAttempt(attempt, method)
			continue
		}
		if len(sourceProbe.missing) == 0 {
			// Match the real install planner's availability semantics. Check()==false
			// means only "not currently satisfied"; AvailabilityChecker can further
			// distinguish that from "this candidate does not exist in the configured
			// repo/index". Without this check, `why` can call a phantom native
			// candidate ready even though Execute will deterministically reject it.
			if !checkAvailable(ctx, ex.probeRunner(tool.Name, displayKind), adapter, tool, method) {
				if err := archIndexError(ctx, ex.probeRunner(tool.Name, displayKind), clan, method); err != nil {
					attempt.Status = "failed"
					attempt.ReasonCode = "native_index_unavailable"
					attempt.Error = err.Error()
					appendAttempt(attempt, method)
					return attempts
				}
				attempt.Status = "skip_unavailable"
				attempt.ReasonCode = ReasonPackageNotFound
				attempt.Error = fmt.Sprintf("%s: package not found in repo/index", displayKind)
				appendAttempt(attempt, method)
				continue
			}
		}
		// Mirror the serial availability gate before claiming a method
		// would install. A tracked origin makes changing methods terminal.
		if detail := trackedMethodConflictMessage(tool.Name, method, tracked); detail != "" {
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonTrackedMethodConflict
			attempt.Error = detail
			blockedByTerminal = detail
			blockedByTrackedMethod = true
			appendAttempt(attempt, method)
			continue
		}
		if sourceProbe.preparationPlan != nil && resolvedPlan != nil {
			projected := *resolvedPlan
			projected.Preparation = sourceProbe.preparationPlan
			resolvedPlan = &projected
			attempt.PlanIntent = resolvedPlan
		}

		// Method is ready and would be attempted.
		if blockedByTerminal != "" {
			// The serial executor aborts at the earlier terminal failure
			// before ever reaching this candidate: report it as blocked,
			// never as runnable.
			attempt.Status = "failed"
			attempt.ReasonCode = ReasonBlockedByTerminal
			attempt.Error = fmt.Sprintf("blocked by terminal error in earlier method: %s", blockedByTerminal)
			appendAttempt(attempt, method)
			continue
		}
		attempt.Status = "would_install"
		var prerequisites []string
		if len(method.Requires) > 0 {
			prerequisites = append(prerequisites, "requires "+strings.Join(method.Requires, ", "))
		}
		for _, item := range sourceProbe.missing {
			prerequisites = append(prerequisites, "missing source "+item.Kind+":"+item.Name)
		}
		if len(prerequisites) > 0 {
			attempt.Error = strings.Join(prerequisites, "; ")
		}
		appendAttempt(attempt, method)
	}

	if len(tool.MethodOnly) > 0 || tool.HasClosedCandidateOrder() {
		selected := make(map[*config.MethodCandidate]bool, len(orderedMethods))
		for _, method := range orderedMethods {
			selected[method] = true
			if method.DeclaredCandidate != nil {
				selected[method.DeclaredCandidate] = true
			}
		}
		for _, method := range tool.Methods {
			if selected[method] {
				continue
			}
			candidate, candidateKnown := declaredCandidateOrdinal(tool, method)
			reasonCode, explanation := ReasonMethodOnly, "excluded by method_only"
			if tool.DeclaresNoStrategy() {
				reasonCode, explanation = ReasonNoStrategy, "excluded by empty candidate_order: no strategy declared"
			} else if tool.HasClosedCandidateOrder() {
				reasonCode, explanation = ReasonCandidateOrder, "excluded by candidate_order"
			}
			attempt := MethodAttempt{
				Kind:           method.Kind,
				Label:          method.Label,
				Status:         "skip_policy",
				ReasonCode:     reasonCode,
				Error:          explanation,
				Candidate:      candidate,
				CandidateKnown: candidateKnown,
			}
			attempt.PlanIntent, _ = candidatePlanIntent(tool, method)
			appendAttempt(attempt, method)
		}
	}

	return attempts
}

// CheckDesiredState probes method candidates in install order and returns the
// first candidate whose resolved identity satisfies desired state. It shares
// candidate selection and V2 plan resolution with ExplainTool, but stops after
// `check` never probes package sources or install availability. When live is
// false, unavailable adapters are skipped; live bypasses that gate.
type CheckResult struct {
	Method       string                  `json:"method,omitempty"`
	Verification plan.VerificationResult `json:"verification"`
}

func (ex *Executor) CheckDesiredState(ctx context.Context, tool *config.Tool, clan string, live bool) (CheckResult, error) {
	if err := tool.CandidateOrderError(); err != nil {
		return CheckResult{}, err
	}
	if tool.DeclaresNoStrategy() {
		return CheckResult{Verification: plan.VerificationResult{
			State:  plan.StateBroken,
			Detail: emptySelectionError(tool).Error(),
		}}, nil
	}
	ctx = omitToolSecretEnvironment(ctx, tool)
	var first CheckResult
	haveFirst := false
	for _, declared := range ex.SelectedMethods(tool, clan) {
		// Share the static selection gate with install, why, and lock:
		// capability exclusion is decided before the when guard, so a
		// candidate that cannot honor the declaration never blocks check
		// on an undecidable is_android fact it would never reach.
		selection := ex.staticCandidateSelection(tool, declared, clan)
		if selection.err != nil {
			if !selection.terminal() {
				continue
			}
			// Terminal: a later satisfied method must not hide an earlier
			// ambiguity or invalid configuration. The serial executor
			// aborts the tool here, so check reports the breakage
			// immediately instead of probing further candidates.
			return CheckResult{
				Method: declared.Kind,
				Verification: plan.VerificationResult{
					State:  plan.StateBroken,
					Detail: selection.err.Error(),
				},
			}, nil
		}
		method := selection.method
		adapter := ex.LookupAdapter(method.Kind)
		if adapter == nil {
			continue
		}
		probe := ex.probeRunner(tool.Name, method.Kind)
		if !live && !adapter.Available(ctx, probe) {
			continue
		}
		intent := selection.intent
		resolved, err := ex.resolveCandidatePlan(ctx, tool, method, adapter, intent, method.Kind)
		if err != nil {
			// Terminal resolution failures (asset mismatch, invalid
			// selector) break the check exactly as they break install and
			// lock. Recoverable availability failures keep falling through
			// to the next method.
			if IsTerminalMethodError(err) {
				return CheckResult{
					Method: method.Kind,
					Verification: plan.VerificationResult{
						State:  plan.StateBroken,
						Detail: err.Error(),
					},
				}, nil
			}
			continue
		}
		verification, err := ex.VerifyResolvedCandidate(ctx, tool, method, resolved)
		if err != nil {
			checked := CheckResult{
				Method: method.Kind,
				Verification: plan.VerificationResult{
					State:  plan.StateBroken,
					Detail: err.Error(),
				},
			}
			if !haveFirst || first.Verification.State == plan.StateAbsent {
				first, haveFirst = checked, true
			}
			continue
		}
		checked := CheckResult{Method: method.Kind, Verification: verification}
		if verification.State == plan.StateSatisfied {
			return checked, nil
		}
		if !haveFirst || first.Verification.State == plan.StateAbsent && verification.State != plan.StateAbsent {
			first, haveFirst = checked, true
		}
	}
	if haveFirst {
		return first, nil
	}
	return CheckResult{Verification: plan.VerificationResult{State: plan.StateAbsent}}, nil
}

// CheckInstalled remains a compatibility wrapper for internal callers.
func (ex *Executor) CheckInstalled(ctx context.Context, tool *config.Tool, clan string, live bool) (string, bool) {
	checked, err := ex.CheckDesiredState(ctx, tool, clan, live)
	return checked.Method, err == nil && checked.Verification.State == plan.StateSatisfied
}
