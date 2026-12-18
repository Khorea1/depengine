package exec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/secret"
	"github.com/Khorea1/depengine/internal/state"
)

const unresolvedCommitMessage = "commit outcome is unresolved and recovery is required"

// attemptOutcome tells attemptMethod what to do after a candidate phase runs.
type attemptOutcome int

const (
	// proceed runs the next phase for the same candidate.
	proceed attemptOutcome = iota
	// nextMethod records the attempt and tries the next method candidate.
	nextMethod
	// finishTool records a terminal tool result; tryMethods returns.
	finishTool
)

// candidateAttempt carries per-candidate mutable state across the attempt
// pipeline. tryMethods iterates candidates; each candidate flows through the
// phases in order and each phase either advances, skips to the next
// candidate, or finishes the tool.
type candidateAttempt struct {
	run                     *runContext
	toolCtx                 context.Context
	tool                    *config.Tool
	method                  *config.MethodCandidate
	declared                *config.MethodCandidate
	displayKind             string
	adapter                 AdapterV2
	planIntent              *plan.ResolvedInstallPlan
	resolved                *plan.ResolvedInstallPlan
	reported                *plan.ResolvedInstallPlan
	attempt                 MethodAttempt
	prepared                candidateSourcePreparation
	probed                  candidateSourcePreparation
	transition              plan.TransitionKind
	preHookRan              bool
	hookAttemptPersisted    bool
	replacementCommitted    bool
	replacementPlanPostHook func() error
	replacementComplete     func(*ToolResult) error
	deferred                bool // availability deferred until missing sources are prepared
	resources               []plan.ResourceUse
	toolStart               time.Time
	resolution              *candidateResolutionSeed
}

// candidateResolutionSeed carries a resolution already performed by an
// earlier read-only planning phase (currently native batch preflight). It lets
// serial fallback preserve the one-resolution-per-candidate invariant.
type candidateResolutionSeed struct {
	method           *config.MethodCandidate
	resolved         *plan.ResolvedInstallPlan
	err              error
	requireUpgrade   bool
	expectedPrevious *state.ToolState
}

// skipCandidate records a non-terminal attempt (skip or recoverable failure)
// and moves on to the next method candidate.
func (ex *Executor) skipCandidate(ac *candidateAttempt, result *ToolResult, status, err string) {
	ac.attempt.Status = status
	ac.attempt.Error = err
	result.Methods = append(result.Methods, ac.attempt)
}

// failCandidate records a failed attempt and a terminal tool failure.
func (ex *Executor) failCandidate(ac *candidateAttempt, result *ToolResult, err string) {
	ex.skipCandidate(ac, result, "failed", err)
	result.Status = StatusFailed
	result.Error = err
	result.Method = ac.displayKind
	result.MethodKind = ac.method.Kind
	result.Duration = time.Since(ac.toolStart).String()
}

// gateStaticIntent builds the static plan intent and enforces the capability
// and when gates. No host probes or mutations happen here.
func (ex *Executor) gateStaticIntent(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	planIntent, mismatch := candidatePlanIntent(ac.tool, ac.method)
	ac.planIntent = ex.hostResolvedPlanIntent(ac.method, planIntent, ac.run.clan)
	ac.attempt.PlanIntent = ac.planIntent

	if mismatch != "" {
		ex.skipCandidate(ac, result, "skip_capability", mismatch)
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_capability", "reason", mismatch)
		return nextMethod
	}

	if ac.method.When != nil && !ac.method.When.Match(ex.facts) {
		reason := ac.method.When.Mismatch(ex.facts)
		ex.skipCandidate(ac, result, "skip_when", reason)
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_when", "requires", fmt.Sprintf("%v", ac.method.When), "reason", reason)
		return nextMethod
	}

	// Distribution specialization runs after merge and before the first
	// effective plan: one matching distribution materializes a conventional
	// candidate copy; none means the method is ineligible on this host;
	// ambiguity aborts the tool (never silent fallback). The intent is
	// rebuilt from the specialized candidate so plan and method can never
	// describe different payloads (same kind, so the capability outcome
	// cannot change). Methods without distributions keep the exact
	// pre-existing flow: passthrough returns the same pointer.
	original := ac.method
	specialized, skipStatus, specErr := ex.specializeMethodForHost(original, ac.run.clan)
	if specErr != nil {
		ex.failCandidate(ac, result, specErr.Error())
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "reason", specErr.Error())
		return finishTool
	}
	if skipStatus != "" {
		ex.skipCandidate(ac, result, skipStatus, "")
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", skipStatus)
		return nextMethod
	}
	if specialized != original {
		ac.method = specialized
		planIntent, mismatch = candidatePlanIntent(ac.tool, ac.method)
		ac.planIntent = ex.hostResolvedPlanIntent(ac.method, planIntent, ac.run.clan)
		ac.attempt.PlanIntent = ac.planIntent
		if mismatch != "" {
			ex.skipCandidate(ac, result, "skip_capability", mismatch)
			ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_capability", "reason", mismatch)
			return nextMethod
		}
	}
	return proceed
}

func nativeTargetExcluded(method *config.MethodCandidate, clan string) bool {
	return method != nil && method.Kind == "native" && method.Config["pkg"] == nil && method.Config["pkg_overrides"] != nil && pkgFromConfig(method, clan) == ""
}

// specializeMethodForHost applies distribution specialization to one method
// candidate. It returns the effective candidate and "" to proceed, a skip
// status to try the next method, or a terminal error (ambiguous manifest).
// Specialization failures are terminal by construction (wrapped in
// terminalError, still matchable via errors.As): zero matches is reported
// as a skip status, never as an error, so any error here describes a broken
// manifest — ambiguous selection or an invalid effective configuration —
// that a fallback method must not hide.
func (ex *Executor) specializeMethodForHost(method *config.MethodCandidate, clan string) (*config.MethodCandidate, string, error) {
	// A manager-only map is a closed set of native targets. Never let
	// the planner's package-name default create a target on another host.
	if nativeTargetExcluded(method, clan) {
		return nil, "skip_when", nil
	}
	specialized, err := config.SpecializeDistribution(method, ex.facts)
	if err != nil {
		return nil, "", &terminalError{err: err}
	}
	if specialized == nil {
		return nil, "skip_no_distribution", nil
	}
	return specialized, "", nil
}

// gateAdapterAvailable resolves the adapter and checks its runtime exists.
// No installation state is consulted here.
func (ex *Executor) gateAdapterAvailable(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	adapter := ex.LookupAdapter(ac.method.Kind)
	if adapter == nil {
		ex.skipCandidate(ac, result, "skip_unavailable", fmt.Sprintf("no adapter for %q", ac.displayKind))
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_no_adapter")
		return nextMethod
	}
	ac.adapter = adapter
	if !adapter.Available(ac.toolCtx, ex.probeRunner(ac.tool.Name, ac.displayKind)) {
		ex.skipCandidate(ac, result, "skip_unavailable", fmt.Sprintf("adapter %q not available", ac.displayKind))
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_unavailable")
		return nextMethod
	}
	return proceed
}

// pinReachedCandidate applies existing legacy identity before resolving the
// concrete plan. Native methods have no v1 selector pins.
func (ex *Executor) pinReachedCandidate(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if ex.pinCandidate != nil && ac.method.Kind != "native" && !native.IsNativeManagerName(ac.method.Kind) {
		method, err := ex.pinCandidate(ac.toolCtx, ac.tool, ac.declared, ac.method)
		if err != nil {
			ex.failCandidate(ac, result, err.Error())
			return finishTool
		}
		ac.method = method
		intent, mismatch := candidatePlanIntent(ac.tool, method)
		if mismatch != "" {
			ex.failCandidate(ac, result, mismatch)
			return finishTool
		}
		ac.planIntent = ex.hostResolvedPlanIntent(method, intent, ac.run.clan)
		ac.attempt.PlanIntent = ac.planIntent
	}
	return proceed
}

// resolveConcretePlan runs the single read-only resolution point and checks
// host compatibility against the concrete plan. Resolution failures happen
// before any mutation. Terminal resolution failures (ambiguous or invalid
// asset selection, integrity-class errors) abort the tool via failCandidate;
// every other resolution failure stays recoverable and falls through to the
// next method, preserving historic availability fallback.
func (ex *Executor) resolveConcretePlan(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	var resolved *plan.ResolvedInstallPlan
	var resolveErr error
	if ac.resolution != nil {
		resolved = ac.resolution.resolved
		resolveErr = ac.resolution.err
	} else {
		resolved, resolveErr = ex.resolveCandidatePlan(ac.toolCtx, ac.tool, ac.method, ac.adapter, ac.planIntent, ac.displayKind)
	}
	if resolveErr != nil {
		if IsTerminalMethodError(resolveErr) {
			ex.failCandidate(ac, result, resolveErr.Error())
			ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "reason", resolveErr.Error())
			return finishTool
		}
		ex.skipCandidate(ac, result, "failed", resolveErr.Error())
		return nextMethod
	}
	ac.resolved = resolved
	ac.attempt.PlanIntent = resolved

	if compatibilityErr := ac.adapter.CheckHostCompatibility(ac.tool, ac.method, ac.resolved, ex.facts, ac.run.clan); compatibilityErr != nil {
		// Host mismatch stays recoverable so another declared method can
		// still be tried. A terminal compatibility error is a broken
		// declaration (for example a pinned archive with no entrypoints)
		// and must fail the tool instead of silently skipping it.
		if IsTerminalMethodError(compatibilityErr) {
			ex.failCandidate(ac, result, compatibilityErr.Error())
			ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "reason", compatibilityErr.Error())
			return finishTool
		}
		ex.skipCandidate(ac, result, "skip_unavailable", compatibilityErr.Error())
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_incompatible_host", "reason", compatibilityErr.Error())
		return nextMethod
	}
	return proceed
}

// gateUnpinnableReplacement catches mutable channel drift before any source
// preparation or hooks. A channel's tracking selector cannot be persisted as
// an immutable replacement target. Other methods keep their existing probe
// sequence; replacement WAL admissibility is checked before lifecycle hooks.
func (ex *Executor) gateUnpinnableReplacement(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if ac.resolved == nil {
		return proceed
	}
	// The native upgrade path already knows a replacement is required. Check
	// its journal target before potentially adding a missing package source.
	if ac.resolution != nil && ac.resolution.requireUpgrade {
		if ex.refuseSharedPackageMutation(ac, result) {
			return finishTool
		}
		return ex.preflightReplacementTarget(ac, result)
	}
	projection, err := plan.ProjectLock(*ac.resolved)
	if err != nil || projection.Stability == plan.LockImmutable ||
		ac.resolved.Identity.RequestedVersion == nil || ac.resolved.Identity.RequestedVersion.Channel == nil {
		return proceed
	}
	// A mutable selector is already concrete enough to verify before a
	// candidate prepares a source. Handle satisfied, indeterminate, and
	// drifted states here; only confirmed absence may proceed to install.
	if detail := ac.run.trackedMethodConflict(ac.tool.Name, ac.method); detail != "" {
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	return ex.gateAlreadyInstalled(ac, result)
}

// gateAlreadyInstalled finishes only when the observed identity satisfies the
// fully resolved desired state. Presence alone is insufficient.
func (ex *Executor) gateAlreadyInstalled(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if ac.resolved == nil {
		return proceed
	}
	verification, err := ex.VerifyResolvedCandidate(ac.toolCtx, ac.tool, ac.method, ac.resolved)
	// An observed external installation is not owned. Its exact satisfied
	// identity may be reported, but no mutation or fallback may replace it.
	if observed, ok := ac.run.trackedTools[ac.tool.Name]; ok && observed.ObservedOnly && (err != nil || verification.State != plan.StateSatisfied) {
		detail := fmt.Sprintf("%s was observed outside depengine; desired state is no longer verified; no automatic repair, upgrade, or adoption; inspect the external installation and run 'depengine forget %s' only after resolving it", ac.tool.Name, ac.tool.Name)
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	if err != nil {
		detail := fmt.Sprintf("%s: verify desired state: %v", ac.displayKind, err)
		ex.skipCandidate(ac, result, "failed", detail)
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "verification_failed", "error", detail)
		return nextMethod
	}
	if ac.resolution != nil && ac.resolution.requireUpgrade {
		if verification.State != plan.StateSatisfied && verification.State != plan.StateDrifted {
			detail := fmt.Sprintf("upgrade requires an observed tracked installation; desired state is %s: %s; run install/repair before upgrade", verification.State, verificationDetail(verification))
			ex.failCandidate(ac, result, detail)
			return finishTool
		}
		// The caller selected this candidate because its tracked version is stale.
		// Adapter observations may only prove package presence, not version equality,
		// so StateSatisfied must not suppress an explicit upgrade.
		ac.transition = plan.TransitionUpgrade
		return ex.preflightReplacementTarget(ac, result)
	}
	decision, decisionErr := plan.TransitionForVerification(verification)
	if decisionErr != nil {
		detail := verificationDetail(verification)
		if detail == "" {
			detail = decisionErr.Error()
		}
		detail = fmt.Sprintf("%s: desired state %s: %s", ac.displayKind, verification.State, detail)
		ex.skipCandidate(ac, result, "failed", detail)
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "verification_"+string(verification.State), "error", detail)
		return nextMethod
	}
	if !decision.Required {
		return ex.finishAlreadyInstalled(ac, result)
	}
	// Only a real transition can mutate the package; a satisfied target is
	// reported as already installed without touching a possibly shared one.
	if ex.refuseSharedPackageMutation(ac, result) {
		return finishTool
	}
	if ex.refuseCrossStateMutation(ac, result) {
		return finishTool
	}
	ac.transition = decision.Transition
	if ac.transition == plan.TransitionUpgrade {
		return ex.preflightReplacementTarget(ac, result)
	}
	return proceed
}

// preflightReplacementTarget rejects a replacement that cannot be journaled
// before any source preparation, prerequisite installation, or lifecycle hook.
// The replacement WAL requires an immutable target and must not be weakened
// to accommodate mutable manager selectors such as Snap channels.
func (ex *Executor) preflightReplacementTarget(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if ex.noImplicitReplacement {
		detail := "policy install cannot replace a drifted target without a current lock; run 'depengine update' and 'depengine upgrade'"
		if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
			detail += "; source rollback failed: " + rollbackErr.Error()
		}
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	projection, err := plan.ProjectLock(*ac.resolved)
	if err == nil {
		err = projection.RequireImmutable()
	}
	if err != nil {
		detail := fmt.Sprintf("%s: upgrade target cannot be journaled safely: %v", ac.displayKind, err)
		// A second probe can discover drift after source preparation. Its
		// transaction must be compensated before rejecting the transition.
		if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
			detail = fmt.Sprintf("%s; source rollback failed: %v", detail, rollbackErr)
		}
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	return proceed
}

func (ex *Executor) finishAlreadyInstalled(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if err := ac.prepared.rollback(ac.toolCtx); err != nil {
		ex.failCandidate(ac, result, fmt.Sprintf("close unused candidate preparation: %v", err))
		return finishTool
	}
	if detail := trackedArtifactConflictMessage(ac.tool.Name, ac.method, ac.resolved, ac.run.trackedTools); detail != "" {
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	result.Status = StatusAlready
	result.Method = ac.displayKind
	result.MethodKind = ac.method.Kind
	result.Config = configForResolvedTarget(ac.method, ac.resolved)
	result.PlanIntent = ac.resolved
	ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "already_installed")
	result.Duration = time.Since(ac.toolStart).String()
	return finishTool
}

// selectCandidateForTransition finishes candidate viability checks before a
// lifecycle hook is allowed to run. Most candidates are selected entirely by
// read-only probes. A candidate whose repository source is missing may require
// transactional source preparation before availability can be known; that
// preparation is rolled back if the subsequent pre-hook fails.
func (ex *Executor) selectCandidateForTransition(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if out := ex.probeSourceAvailability(ac, result); out != proceed {
		return out
	}
	if out := ex.prepareMissingSources(ac, result); out != proceed {
		return out
	}
	return ex.recheckPostPrepareAvailability(ac, result)
}

// unavailableReason explains a failed availability probe. A real install
// syncs the native package index before probing, but a dry run must not
// mutate the host, so it probes the current cache. When that cache may be
// stale or empty, saying "not found in repo/index" would assert something
// the probe never established: the package can exist upstream and still be
// installed by the non-dry run. Name that limit instead.
func (ex *Executor) unavailableReason(rc *runContext, displayKind string, method *config.MethodCandidate) string {
	if ex.dryRun && rc != nil && methodUsesNativeIndex(method, rc.clan) && native.BuildSyncCmd(rc.clan) != nil {
		return fmt.Sprintf("%s: package not found in the current package index; the index would be synced before install", displayKind)
	}
	return fmt.Sprintf("%s: package not found in repo/index", displayKind)
}

// methodUsesNativeIndex reports whether a candidate's availability is answered
// by the native manager's repository index, including explicit manager kinds
// that mutate the same database.
func methodUsesNativeIndex(method *config.MethodCandidate, clan string) bool {
	if method == nil || clan == "" {
		return false
	}
	if method.Kind == "native" || method.Kind == clan {
		return true
	}
	mapped, ok := native.ManagerNameToClan(method.Kind)
	return ok && mapped == clan
}

func archIndexError(ctx context.Context, rn run.Runner, clan string, method *config.MethodCandidate) error {
	if clan != "arch" || !methodUsesNativeIndex(method, clan) {
		return nil
	}
	res := run.RunWithEnv(ctx, rn, map[string]string{"LC_ALL": "C"}, nil, "pacman", "-Si", "__depengine_index_probe__")
	if res.Err != nil || res.WaitErr != nil {
		return fmt.Errorf("cannot verify pacman repository indexes; inspect pacman before retrying")
	}
	if strings.Contains(string(res.Stderr), "database file for") && strings.Contains(string(res.Stderr), "does not exist") {
		return fmt.Errorf("pacman repository index is incomplete; run 'sudo pacman -Syu' before retrying")
	}
	if res.ExitCode != 1 || !strings.Contains(string(res.Stderr), "was not found") {
		return fmt.Errorf("cannot verify pacman repository indexes; inspect pacman before retrying")
	}
	return nil
}

// probeSourceAvailability is the read-only part of candidate selection. A
// package backed by a source that is currently absent cannot be judged by
// the manager's current repository index: "not found" may be exactly what
// the declared source is meant to change.
func (ex *Executor) probeSourceAvailability(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	sources, err := sourcesForResolvedPlan(ac.method.Sources, ac.resolved)
	if err != nil {
		ex.skipCandidate(ac, result, "failed", err.Error())
		return nextMethod
	}
	sourceProbe, err := probeCandidateSources(ac.toolCtx, ac.run.sources, sources)
	if err != nil {
		ex.skipCandidate(ac, result, "failed", err.Error())
		return nextMethod
	}
	ac.deferred = len(sourceProbe.missing) > 0
	ac.probed = sourceProbe
	if !ac.deferred && !checkAvailable(ac.toolCtx, ex.probeRunner(ac.tool.Name, ac.displayKind), ac.adapter, ac.tool, ac.method) {
		if err := archIndexError(ac.toolCtx, ex.probeRunner(ac.tool.Name, ac.displayKind), ac.run.clan, ac.method); err != nil {
			ex.failCandidate(ac, result, err.Error())
			return finishTool
		}
		ex.skipCandidate(ac, result, "skip_unavailable", ex.unavailableReason(ac.run, ac.displayKind, ac.method))
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_not_in_repo")
		return nextMethod
	}
	// A new preference is not permission to create a second physical install.
	// Check after read-only eligibility but before any source preparation,
	// verification shortcut, pre-hook, prerequisite or installer mutation.
	if detail := ac.run.trackedMethodConflict(ac.tool.Name, ac.method); detail != "" {
		ex.failCandidate(ac, result, detail)
		return finishTool
	}
	return proceed
}

// refuseSharedPackageMutation refuses a mutating install, upgrade or
// replacement of a package that another tracked tool already records under the
// same method kind and package specifier. Already-satisfied targets are not
// blocked: they cause no host mutation. A possibly shared physical
// installation is never changed implicitly on behalf of a different logical
// tool.
func (ex *Executor) refuseSharedPackageMutation(ac *candidateAttempt, result *ToolResult) bool {
	detail := ac.run.declaredSharedPackageConflict(ac.tool.Name, ac.method, ac.resolved)
	if detail == "" {
		return false
	}
	ex.failCandidate(ac, result, detail)
	return true
}

// refuseCrossStateMutation refuses to mutate a package another live state root
// tracks unless both sides resolve to the same concrete version. This path is
// reached only when the current operation really transitions the host, so a
// satisfied target is still reported without touching a shared package. A
// missing, channel or otherwise non-concrete version on either side is an
// unproven conflict and fails closed: installing it could silently replace
// bytes the other root depends on.
func (ex *Executor) refuseCrossStateMutation(ac *candidateAttempt, result *ToolResult) bool {
	if ac.method == nil || ac.resolved == nil {
		return false
	}
	detail, err := crossStateMutationConflict(ac.tool.Name, ac.method.Kind, ac.run.clan, crossStatePackage(ac.resolved, ac.method), crossStateVersion(ac.resolved, ac.method))
	if err != nil {
		ex.failCandidate(ac, result, err.Error())
		return true
	}
	if detail == "" {
		return false
	}
	ex.failCandidate(ac, result, detail)
	return true
}

// crossStatePackage and crossStateVersion read the same concrete identity the
// transition would install, falling back to the declared method config.
func crossStatePackage(resolved *plan.ResolvedInstallPlan, method *config.MethodCandidate) string {
	if resolved != nil {
		if pkg := resolved.Identity.Package; pkg != "" {
			return pkg
		}
	}
	pkg, _ := method.Config["pkg"].(string)
	return pkg
}

func crossStateVersion(resolved *plan.ResolvedInstallPlan, method *config.MethodCandidate) string {
	if resolved != nil {
		if version := resolved.Identity.Version; version != "" {
			return version
		}
	}
	version, _ := method.Config["version"].(string)
	return version
}

// crossStateMutationConflict builds the refusal for a package another live
// state root tracks. Equal concrete versions are compatible; anything that
// cannot be proven equal fails closed. Shared by the serial path and native
// batch planning so the batch shortcut cannot bypass the guard.
func crossStateMutationConflict(toolName, kind, clan, pkg, version string) (string, error) {
	conflict, err := state.ConflictingHostRootVersionKinds(native.PackageDatabaseKinds(kind, clan), pkg, version)
	if err != nil {
		return "", fmt.Errorf("cannot verify other state roots; repair registry or state access before installing: %w", err)
	}
	if conflict == nil {
		return "", nil
	}
	owner := "schema " + conflict.SchemaPath
	if conflict.SchemaPath == "" {
		owner = "no recorded schema"
	}
	if conflict.Incomparable {
		tracked := conflict.OtherVersion
		if tracked == "" {
			tracked = "an unknown version"
		}
		requested := "an unspecified version"
		if state.ComparableVersion(version) {
			requested = "version " + version
		}
		return fmt.Sprintf("installing %q would change %s package %q to %s, but state root %s (%s) tracks it at %s; depengine cannot prove those are the same bytes, so it refuses to mutate the shared package; resolve it there first (set that XDG_STATE_HOME and upgrade, remove, or forget it) or pin an exact version on both sides", toolName, kind, pkg, requested, conflict.StatePath, owner, tracked), nil
	}
	return fmt.Sprintf("installing %q would replace %s package %q with version %s, but state root %s (%s) tracks version %s; resolve it there first (set that XDG_STATE_HOME and upgrade, remove, or forget it) before changing the shared package here", toolName, kind, pkg, version, conflict.StatePath, owner, conflict.OtherVersion), nil
}

// prepareMissingSources materializes absent sources transactionally. The WAL
// transaction key identifies the stable candidate intent, not a mutable
// resolved release: persisting the resolved plan here would break recovery
// identity across runs.
func (ex *Executor) prepareMissingSources(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	prepared, err := ex.prepareCandidateSources(ac.toolCtx, ac.run.sources, ac.tool.Name, ac.method.Kind, ac.planIntent, ac.probed)
	if err != nil {
		ex.skipCandidate(ac, result, "failed", err.Error())
		if preparationBlocked(err) {
			result.Status = StatusFailed
			result.Error = err.Error()
			result.Method = ac.displayKind
			result.MethodKind = ac.method.Kind
			result.Duration = time.Since(ac.toolStart).String()
			return finishTool
		}
		return nextMethod
	}
	ac.prepared = prepared
	return proceed
}

// recheckPostPrepareAvailability re-runs the read-only repository check once
// a missing host source exists. A dry-run cannot materialize the source, so
// it intentionally reports the selected prepare+commit plan without
// pretending the old index is authoritative for the post-prepare state.
func (ex *Executor) recheckPostPrepareAvailability(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	// A missing host source makes pre-prepare repository availability
	// inconclusive. If the target is still unavailable, compensate the
	// source transaction and allow fallback.
	if ac.deferred && !ex.dryRun && !checkAvailable(ac.toolCtx, ex.probeRunner(ac.tool.Name, ac.displayKind), ac.adapter, ac.tool, ac.method) {
		if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
			ex.failCandidate(ac, result, fmt.Sprintf("%s: package not found after source preparation; source rollback failed: %v", ac.displayKind, rollbackErr))
			return finishTool
		}
		if err := archIndexError(ac.toolCtx, ex.probeRunner(ac.tool.Name, ac.displayKind), ac.run.clan, ac.method); err != nil {
			ex.failCandidate(ac, result, err.Error())
			return finishTool
		}
		ex.skipCandidate(ac, result, "skip_unavailable", fmt.Sprintf("%s: package not found in repo/index after source preparation", ac.displayKind))
		ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "skip_not_in_repo_after_prepare")
		return nextMethod
	}
	return proceed
}

// runCandidatePreinstall executes only the before-hook schedule for the
// candidate and concrete transition selected by verification. The report flag
// is recorded only after that same transition commits.
func (ex *Executor) runCandidatePreinstall(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	// A before-hook is arbitrary code, so its effects are unknown even when it
	// succeeds. Persist the same durable installer-entry boundary the adapter
	// gets, so a later failure or retry cannot silently re-run the hook. Only
	// candidates without a preparation journal are covered here; those
	// journals already have their own recovery boundary. For upgrades the
	// replacement WAL adopts and releases this marker when it is durably
	// created, so recovery never sees a stale hook boundary for the same tool.
	if !ex.dryRun && ex.schemaPath != "" && ac.prepared.tx == nil &&
		(ac.transition == plan.TransitionInstall || ac.transition == plan.TransitionUpgrade) {
		hooks, err := ac.resolved.HookSchedule(ac.transition, plan.HookBefore)
		if err != nil {
			ex.failCandidate(ac, result, fmt.Sprintf("resolve %s: %v", lifecycleHookPhase(ac.transition, plan.HookBefore), err))
			return finishTool
		}
		if ex.anyHookWillRun(hooks) {
			if attemptErr := ex.beginOrdinaryInstallAttempt(ac.toolCtx, ac.tool.Name, ac.displayKind, ac.method.Kind); attemptErr != nil {
				ex.failCandidate(ac, result, attemptErr.Error())
				return finishTool
			}
			ac.hookAttemptPersisted = true
		}
	}

	preCtx, preCancel := context.WithTimeoutCause(ac.toolCtx, ex.methodTimeout, errMethodTimeout)
	ran, err := ex.runLifecycleHooks(preCtx, ac.tool.Name, ac.resolved, ac.transition, plan.HookBefore)
	preCancel()
	ac.preHookRan = ran
	if err == nil {
		return proceed
	}

	phase := lifecycleHookPhase(ac.transition, plan.HookBefore)
	detail := fmt.Sprintf("%s: %v", phase, methodTimeoutError(context.Cause(preCtx), ex.toolTimeout, ex.methodTimeout, err))
	if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
		detail = fmt.Sprintf("%s; source rollback failed: %v", detail, rollbackErr)
	}
	ex.failCandidate(ac, result, detail)
	ex.logWarn(ac.toolCtx, phase, "tool", ac.tool.Name, "method", ac.displayKind, "error", detail)
	return finishTool
}

// requireMethodPrerequisites installs lazy method.requires edges. They are
// mutations too, so they run only after the candidate has survived every
// availability gate that can be answered before the target install.
func (ex *Executor) requireMethodPrerequisites(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	var prerequisiteUses []plan.ResourceUse
	var err error
	if ac.prepared.tx != nil {
		err = ac.prepared.tx.suspend()
	}
	if err == nil {
		prerequisiteUses, err = ex.ensureMethodDependencies(ac.toolCtx, ac.run, ac.tool, ac.method)
	}
	if ac.prepared.tx != nil {
		if resumeErr := ac.prepared.tx.resume(ac.toolCtx); err == nil {
			err = resumeErr
		}
	}
	if err == nil && len(ac.method.Requires) > 0 && ac.prepared.tx == nil {
		prepared := ac.prepared
		prepared.transactionRequired = true
		if prepared.preparationPlan == nil {
			empty := plan.PreparationPlan{}
			prepared.preparationPlan = &empty
		}
		prepared, err = ex.prepareCandidateSources(ac.toolCtx, ac.run.sources, ac.tool.Name, ac.method.Kind, ac.planIntent, prepared)
		if err == nil {
			ac.prepared = prepared
		}
	}
	if err != nil {
		rollbackErr := ac.prepared.rollback(ac.toolCtx)
		detail := err.Error()
		if rollbackErr != nil {
			detail = fmt.Sprintf("%s; source rollback failed: %v", detail, rollbackErr)
		}
		// A prerequisite failure after a before-hook ran must not try another
		// method: the hook already made effects unknown, and the next candidate
		// would run its own potentially mutating before-hook.
		if rollbackErr != nil || ac.preHookRan {
			if ac.preHookRan && rollbackErr == nil {
				detail += "; the before-install hook already ran, so no other method is tried"
			}
			ex.failCandidate(ac, result, detail)
			return finishTool
		}
		ex.skipCandidate(ac, result, "failed", detail)
		return nextMethod
	}
	ac.resources = append([]plan.ResourceUse(nil), ac.prepared.resourceUses...)
	ac.resources = append(ac.resources, prerequisiteUses...)

	// Preparation is projected into the same concrete plan in both modes:
	// dry-run PlanIntent == plan that would be executed,
	// real PlanIntent == plan that was executed.
	ac.reported = ac.resolved
	if ac.reported != nil && ac.prepared.preparationPlan != nil {
		projected := *ac.reported
		projected.Preparation = ac.prepared.preparationPlan
		ac.reported = &projected
	}
	ac.attempt.PlanIntent = ac.reported
	return proceed
}

// reconcileFailedOwnerCommit checks whether a failed installer nonetheless
// committed its desired target. A negative observation cannot prove that no
// unrelated effects occurred, so it never resolves the WAL as not applied.
func (ex *Executor) reconcileFailedOwnerCommit(ac *candidateAttempt) (bool, error) {
	if ac == nil || ac.prepared.tx == nil || ac.planIntent == nil || ac.adapter == nil {
		return false, errors.New("owner commit recovery context is incomplete")
	}
	observation := ex.observeRecoveryCandidate(ac.toolCtx, ac.tool, ac.method, ac.planIntent, ac.adapter)
	desired := projectVerificationIdentity(ac.method, ac.planIntent.Identity)
	decision, err := ac.prepared.tx.locked.PreparationRecovery(ac.prepared.tx.key, ac.prepared.tx.plan, &desired, &observation)
	if err != nil {
		return false, err
	}
	return decision.Action == plan.RecoveryFinalizeCommit, nil
}

func (ex *Executor) failPostInstallVerification(ac *candidateAttempt, result *ToolResult, err error) attemptOutcome {
	detail := "post-install verification failed: " + run.RedactSensitiveText(err.Error())
	if ac.prepared.tx != nil {
		if leaveErr := ac.prepared.leaveCommitUnresolved(); leaveErr != nil {
			detail += "; preserve unresolved preparation journal: " + run.RedactSensitiveText(leaveErr.Error())
		}
		detail += "; " + unresolvedCommitMessage
	} else {
		detail += "; install command succeeded, but external effects may remain"
	}
	result.fallbackStopped = true
	ex.failCandidate(ac, result, detail)
	ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "post_install_verification_failed", "error", result.Error)
	return finishTool
}

// installCandidate executes the dry-run terminal or the real commit+install
// sequence. After installer entry, unknown effects prevent cross-manager
// fallback; only explicitly proven pre-entry failures may try another method.
func (ex *Executor) installCandidate(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	if ex.dryRun {
		return ex.finishWouldInstall(ac, result)
	}

	// The dependency graph may schedule two installs for the same package
	// manager on one level. Serialize them here so --jobs never turns a valid
	// plan into lock contention; other managers keep running in parallel.
	unlockManager := ex.lockExclusiveManager(ac.method.Kind, ac.run.clan, ac.run.nativeManagerName)
	defer unlockManager()

	ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "installing")
	runner := ex.mutationRunner(ac.tool.Name, ac.displayKind)
	methodCtx := ac.toolCtx
	methodCancel := func() {}
	if ex.methodTimeout > 0 {
		methodCtx, methodCancel = context.WithTimeoutCause(ac.toolCtx, ex.methodTimeout, errMethodTimeout)
	}

	// Resolve auth only after this candidate survives every planning and
	// preparation gate. Credentials stay in this method call's context.
	credentialCtx, credentialErr := ex.executionCredentialContext(methodCtx, ac.method)
	if credentialErr != nil {
		methodCancel()
		detail := credentialErr.Error()
		if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
			detail += "; source rollback failed"
			ex.failCandidate(ac, result, detail)
			return finishTool
		}
		ex.skipCandidate(ac, result, "failed", detail)
		return nextMethod
	}
	methodCtx = credentialCtx

	// Replacement owns its own WAL ordering: remove old, commit prepared sources,
	// then install the exact target. Ordinary installs persist commit intent here.
	if ac.transition == plan.TransitionUpgrade {
		outcome := ex.replaceCandidate(ac, result, runner, methodCtx)
		methodCancel()
		return outcome
	}

	// Persist the commit boundary before the adapter can mutate the target. If
	// the install process dies after this point, recovery must reconcile the
	// target instead of assuming candidate preparation is safe to undo.
	if err := ac.prepared.planCommit(ac.resources); err != nil {
		methodCancel()
		rollbackErr := resolveFailedPreparationCommit(err, ac.prepared.leaveCommitUnresolved, func() error {
			return ac.prepared.rollback(ac.toolCtx)
		})
		detail := err.Error()
		if rollbackErr != nil {
			detail = fmt.Sprintf("%s; source rollback failed: %v", detail, rollbackErr)
		}
		ex.skipCandidate(ac, result, "failed", detail)
		result.Status = StatusFailed
		result.Error = detail
		result.Method = ac.displayKind
		result.MethodKind = ac.method.Kind
		result.Duration = time.Since(ac.toolStart).String()
		return finishTool
	}

	// The normal no-source path had no WAL. Persist an entry marker even when
	// the native inventory can later report the package as present: an
	// interrupted install script is not equivalent to a completed installation.
	ordinaryAttempt := ac.prepared.tx == nil && ex.schemaPath != ""
	if ordinaryAttempt && !ac.hookAttemptPersisted {
		if attemptErr := ex.beginOrdinaryInstallAttempt(ac.toolCtx, ac.tool.Name, ac.displayKind, ac.method.Kind); attemptErr != nil {
			methodCancel()
			ex.failCandidate(ac, result, attemptErr.Error())
			return finishTool
		}
	}
	err := ac.adapter.InstallResolved(methodCtx, runner, ac.tool, ac.method, ac.reported)
	if err == nil {
		verification, verifyErr := ex.VerifyResolvedCandidate(methodCtx, ac.tool, ac.method, ac.resolved)
		methodCause := context.Cause(methodCtx)
		methodCancel()
		verifyErr = methodTimeoutError(methodCause, ex.toolTimeout, ex.methodTimeout, verifyErr)
		if verifyErr == nil && verification.State != plan.StateSatisfied {
			verifyErr = fmt.Errorf("resolved target is %s: %s", verification.State, run.RedactSensitiveText(verificationDetail(verification)))
		}
		if verifyErr != nil {
			return ex.failPostInstallVerification(ac, result, verifyErr)
		}
		return ex.finishInstalled(ac, result)
	}
	methodCause := context.Cause(methodCtx)
	methodCancel()
	if errors.Is(methodCause, errToolTimeout) {
		err = fmt.Errorf("tool timeout (%v) exceeded", ex.toolTimeout)
	} else if errors.Is(methodCause, errMethodTimeout) {
		err = fmt.Errorf("method timeout (%v) exceeded", ex.methodTimeout)
	}

	if IsTerminalMethodError(err) {
		result.fallbackStopped = true
		// Terminal install failures (integrity mismatches and other
		// contract-terminal errors) must not silently switch source to the
		// next method. With an active preparation transaction the commit
		// boundary stays explicitly unresolved, exactly as for any other
		// post-commit install failure; without one, roll back preparation
		// and fail the tool.
		if ac.prepared.tx != nil {
			_ = ac.prepared.leaveCommitUnresolved()
			ex.failCandidate(ac, result, fmt.Sprintf("install failed after transactional preparation: %v; %s", err, unresolvedCommitMessage))
			ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "commit_unresolved", "error", result.Error)
			return finishTool
		}
		if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
			ex.failCandidate(ac, result, fmt.Sprintf("install failed: %v; source rollback failed: %v", err, rollbackErr))
			ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "rollback_failed", "error", result.Error)
			return finishTool
		}
		ex.failCandidate(ac, result, err.Error())
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "error", err.Error())
		return finishTool
	}

	if ac.prepared.tx != nil {
		if !ac.prepared.prerequisite && len(ac.prepared.tx.plan.Prepare) == 0 && len(ac.prepared.tx.plan.CommitUses) > 0 {
			committed, probeErr := ex.reconcileFailedOwnerCommit(ac)
			if probeErr == nil && committed {
				return ex.finishInstalled(ac, result)
			}
		}
		result.fallbackStopped = true
		_ = ac.prepared.leaveCommitUnresolved()
		ex.failCandidate(ac, result, fmt.Sprintf("install failed after transactional preparation: %v; %s", err, unresolvedCommitMessage))
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "commit_unresolved", "error", result.Error)
		return finishTool
	}
	if rollbackErr := ac.prepared.rollback(ac.toolCtx); rollbackErr != nil {
		result.fallbackStopped = true
		ex.failCandidate(ac, result, fmt.Sprintf("install failed: %v; source rollback failed: %v", err, rollbackErr))
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "rollback_failed", "error", result.Error)
		return finishTool
	}
	// An explicit pre-entry error is the only adapter-side evidence that
	// permits fallback after InstallResolved returns an error. Earlier hooks
	// and prerequisites are independently mutating, so they disqualify it.
	// A method timeout or cancelled tool also never falls through.
	if errors.Is(err, ErrInstallNotStarted) && !ac.preHookRan &&
		len(ac.method.Requires) == 0 && len(ac.method.Sources) == 0 && len(ac.resources) == 0 &&
		methodCause == nil && ac.toolCtx.Err() == nil {
		if ordinaryAttempt {
			if clearErr := ex.discardUnstartedInstallAttempt(ac.toolCtx, ac.tool.Name); clearErr != nil {
				ex.failCandidate(ac, result, fmt.Sprintf("release proven-unstarted install attempt: %v", clearErr))
				return finishTool
			}
		}
		ex.skipCandidate(ac, result, "failed", err.Error())
		ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "install_not_started", "error", err.Error())
		return nextMethod
	}
	result.fallbackStopped = true
	detail := fmt.Sprintf("install outcome unknown after invoking %s: %v; inspect the package manager before retrying or changing methods", ac.displayKind, err)
	ex.failCandidate(ac, result, detail)
	ex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "install_outcome_unknown", "error", result.Error)
	return finishTool
}

func resolveFailedPreparationCommit(err error, leave, rollback func() error) error {
	if errors.Is(err, state.ErrPublicationIndeterminate) {
		return leave()
	}
	return rollback()
}

type httpCredentialReference struct {
	purpose   HTTPBearerPurpose
	reference plan.SecretReference
}

// Sidecar fields are accessed by name because their config declaration is
// maintained in the config package, outside this execution slice.
func httpCredentialReferences(method *config.MethodCandidate) []httpCredentialReference {
	refs := make([]httpCredentialReference, 0, 3)
	if method.SecretRef != nil {
		refs = append(refs, httpCredentialReference{HTTPBearerArtifact, secretPlanReference(method.SecretRef)})
	}
	if method.ChecksumSecretRef != nil {
		refs = append(refs, httpCredentialReference{HTTPBearerChecksum, secretPlanReference(method.ChecksumSecretRef)})
	}
	if method.SignatureSecretRef != nil {
		refs = append(refs, httpCredentialReference{HTTPBearerSignature, secretPlanReference(method.SignatureSecretRef)})
	}
	return refs
}

// HTTPBearerRequired reports whether a candidate declares a credential for
// the given request purpose. Adapters use it to fail closed if called without
// the executor's resolved runtime context.
func HTTPBearerRequired(method *config.MethodCandidate, purpose HTTPBearerPurpose) bool {
	for _, ref := range httpCredentialReferences(method) {
		if ref.purpose == purpose {
			return true
		}
	}
	return false
}

func secretPlanReference(ref *config.SecretReference) plan.SecretReference {
	return plan.SecretReference{Provider: ref.Provider, Name: ref.Name}
}

func secretResolutionClass(err error, credential string) string {
	switch {
	case errors.Is(err, secret.ErrSecretMissing):
		return "missing"
	case errors.Is(err, secret.ErrSecretEmpty), err == nil && credential == "":
		return "empty"
	case errors.Is(err, secret.ErrUnsupportedProvider):
		return "unsupported provider"
	case errors.Is(err, secret.ErrInvalidReference):
		return "invalid reference"
	default:
		return "resolution failed"
	}
}

// finishWouldInstall records the dry-run terminal result. Planning only:
// post-install hooks are rendered, never executed.
func (ex *Executor) finishWouldInstall(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	result.Status = StatusWouldInstall
	result.Method = ac.displayKind
	result.MethodKind = ac.method.Kind
	result.PlanIntent = ac.reported
	ac.attempt.PlanIntent = ac.reported
	ac.attempt.Status = "success"
	result.Methods = append(result.Methods, ac.attempt)
	ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "would_install")
	postCtx, postCancel := context.WithTimeoutCause(ac.toolCtx, ex.methodTimeout, errMethodTimeout)
	_, _ = ex.runLifecycleHooks(postCtx, ac.tool.Name, ac.reported, ac.transition, plan.HookAfter)
	postCancel()
	result.Duration = time.Since(ac.toolStart).String()
	return finishTool
}

// finishInstalled records a successful install. Replacement state/resources
// are already committed under an active WAL; the WAL closes only after the
// after-upgrade hook has returned.
func (ex *Executor) finishInstalled(ac *candidateAttempt, result *ToolResult) attemptOutcome {
	result.Status = StatusInstalled
	result.InstallCommitted = true
	result.PreinstallDone = ac.preHookRan
	result.Method = ac.displayKind
	result.MethodKind = ac.method.Kind
	result.Config = configForResolvedTarget(ac.method, ac.resolved)
	result.PlanIntent = ac.reported
	result.ResourceUses = append([]plan.ResourceUse(nil), ac.resources...)
	result.OwnsArchivePayload = ac.method.OwnsArchivePayload

	var finalizeErr error
	if ac.replacementCommitted {
		// The installed ToolState and ownership are already durable with the WAL.
	} else if ac.prepared.tx != nil {
		current := ac.prepared.tx.locked.State()
		ex.prepareStateMetadata(current)
		existing, hadExisting := current.Tools[ac.tool.Name]
		toolState := ex.toolStateForResult(ac.toolCtx, ac.tool, *result, existing, hadExisting, !ac.tool.DependencyOnly)
		var trackedUses []plan.ResourceUse
		if ac.prepared.prerequisite {
			resource, resourceErr := plan.PrerequisiteResource(ac.tool.Name)
			if resourceErr != nil {
				_ = ac.prepared.leaveCommitUnresolved()
				finalizeErr = resourceErr
			} else {
				trackedUses = []plan.ResourceUse{{Resource: resource, Created: true}}
			}
		}
		if finalizeErr == nil {
			finalizeErr = ac.prepared.finalizeCommitWithTool(ac.tool.Name, ac.tool.Name, toolState, trackedUses)
		}
	}
	if finalizeErr != nil {
		result.Status = StatusFailed
		result.Error = finalizeErr.Error()
		result.Duration = time.Since(ac.toolStart).String()
		return finishTool
	}

	result.RebootRequired = ac.method.RebootRequired
	ex.logDebug(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "installed")
	if ac.replacementCommitted {
		hooks, err := ac.reported.HookSchedule(ac.transition, plan.HookAfter)
		if err != nil {
			result.Status = StatusFailed
			result.Error = fmt.Sprintf("resolve replacement after-upgrade hook: %v", err)
			result.Duration = time.Since(ac.toolStart).String()
			return finishTool
		}
		if len(hooks) > 0 {
			if ac.replacementPlanPostHook == nil {
				result.Status = StatusFailed
				result.Error = "replacement post-hook boundary is unavailable"
				return finishTool
			}
			if err := ac.replacementPlanPostHook(); err != nil {
				result.Status = StatusFailed
				result.Error = fmt.Sprintf("persist replacement post-hook boundary: %v", err)
				result.Duration = time.Since(ac.toolStart).String()
				return finishTool
			}
		}
	}

	postCtx, postCancel := context.WithTimeoutCause(ac.toolCtx, ex.methodTimeout, errMethodTimeout)
	postRan, perr := ex.runLifecycleHooks(postCtx, ac.tool.Name, ac.reported, ac.transition, plan.HookAfter)
	postCause := context.Cause(postCtx)
	postCancel()
	if perr != nil {
		result.Status = StatusFailed
		perr = methodTimeoutError(postCause, ex.toolTimeout, ex.methodTimeout, perr)
		result.Error = fmt.Sprintf("%s: %v", lifecycleHookPhase(ac.transition, plan.HookAfter), perr)
		result.PostinstallDone = false
		if ac.replacementCommitted && ac.replacementComplete != nil {
			if err := ac.replacementComplete(result); err != nil {
				result.Error += fmt.Sprintf("; resolve replacement WAL: %v", err)
			}
		}
		result.Duration = time.Since(ac.toolStart).String()
		return finishTool
	}
	result.PostinstallDone = postRan
	if ac.replacementCommitted {
		if ac.replacementComplete == nil {
			result.Status = StatusFailed
			result.Error = "replacement completion is unavailable"
			return finishTool
		}
		if err := ac.replacementComplete(result); err != nil {
			result.Status = StatusFailed
			result.Error = fmt.Sprintf("complete replacement state: %v", err)
			result.Duration = time.Since(ac.toolStart).String()
			return finishTool
		}
	}
	result.Duration = time.Since(ac.toolStart).String()
	return finishTool
}

// finishExhausted distinguishes a platform-gated tool from one whose
// applicable methods were unavailable once every candidate is spent.
func (ex *Executor) finishExhausted(result *ToolResult, lastMethodKind string, toolStart time.Time) {
	result.Status = StatusSkippedWhen
	for _, m := range result.Methods {
		if m.Status == "failed" {
			result.Status = StatusFailed
			break
		}
		if m.Status != "skip_when" {
			result.Status = StatusSkippedUnavailable
		}
	}
	if len(result.Methods) > 0 {
		last := result.Methods[len(result.Methods)-1]
		result.Error = last.Error
		result.Method = last.Kind
		result.MethodKind = lastMethodKind
		result.PlanIntent = last.PlanIntent
	}
	result.Duration = time.Since(toolStart).String()
}
