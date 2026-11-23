package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// newRemoveCmd builds `depengine remove`.
func newRemoveCmd() *cobra.Command {
	removeAll := new(bool)
	removeDryRun := new(bool)
	removeSchema := new(string)
	removeOnly := new(string)
	removeForce := new(bool)
	removeQuiet := new(bool)
	removeJSON := new(bool)
	removeFormat := new(string)

	cmd := &cobra.Command{
		Use:     "remove [tool...]",
		Aliases: []string{"rm", "uninstall"},
		Short:   ifPT("Remover ferramentas do sistema", "Remove tools from the system"),
		Long:    ifPT("Observa o alvo rastreado antes da remoção. Alvos comprovadamente ausentes liberam state e ownership; ferramentas apenas observadas externamente, assim como estados drifted, unknown ou broken, não são removidas. Se a instalação mudou fora do depengine, use 'depengine forget' para largar o rastreamento e limpe manualmente.", "Observes the tracked target before removal. Proven-absent targets release state and ownership; externally observed tools and drifted, unknown or broken observations preserve state and fail. If the installation changed outside depengine, use 'depengine forget' to drop tracking and clean up manually."),
		Example: `  depengine remove bat                  # remove one tool
  depengine remove bat lsd --dry-run    # preview the removal
  depengine remove --all --force        # remove everything without prompting`,
		GroupID: groupManage,
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(removeFormat, removeJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runRemove(cmd.Context(), args, removeAll, removeDryRun, removeSchema, removeOnly, removeForce, removeQuiet, removeJSON)
		},
	}
	f := cmd.Flags()
	f.BoolVar(removeAll, "all", false, "remove all tools")
	f.BoolVar(removeDryRun, "dry-run", false, "show what would be removed")
	f.StringVar(removeSchema, "schema", "", "path to schema.toml (optional, for validation)")
	f.StringVar(removeOnly, "only", "", "only remove specific tool (alternative to positional arg)")
	f.BoolVar(removeForce, "force", false, "skip confirmation when removing all tools")
	f.BoolVar(removeQuiet, "quiet", false, "suppress per-tool status lines")
	f.BoolVar(removeJSON, "json", false, "shorthand for --format=json")
	f.StringVar(removeFormat, "format", "text", "output format: text or json")
	return cmd
}

// removeSession carries per-invocation removal state shared by the phase
// helpers. State aliases the locked (or unlocked, for dry-run) state loaded by
// runRemove and is mutated in place throughout the removal flow.
type removeSession struct {
	ctx              context.Context
	runner           run.Runner
	executor         *exec.Executor
	clan             string
	state            *state.State
	schemaTools      map[string]*config.Tool
	schemaAURHelper  string
	dryRun           bool
	requestedRemoval map[string]bool
	removedThisRun   map[string]bool
}

// runRemove validates flags and configures a run-scoped executor before
// delegating the state, selection, removal, ownership, and persistence flow.
func runRemove(ctx context.Context, removeArgs []string, removeAll, removeDryRun *bool, removeSchema, removeOnly *string, removeForce, removeQuiet, removeJSON *bool) error {
	if err := validateRemoveFlags(removeAll, removeOnly); err != nil {
		return err
	}

	facts := gatherRemoveFacts()
	executor := exec.New()
	exec.WithRunner(run.OSExecRunner{})(executor)
	if *removeQuiet {
		exec.WithQuiet()(executor)
	}
	if facts != nil {
		clan := platform.ResolveFamily(facts)
		exec.WithFacts(facts)(executor)
		exec.WithDefaultMethodOrder(config.DefaultMethodOrder)(executor)
		exec.WithAdapters(exec.NewNativeAdapter(clan))(executor)
	}
	return runRemoveWithExecutor(ctx, removeArgs, removeAll, removeDryRun, removeSchema, removeOnly, removeForce, removeJSON, executor, facts)
}

// runRemoveWithExecutor runs the complete state-driven removal flow using the
// supplied executor. Keeping executor construction outside this seam lets
// in-process callers inject adapters without changing the process registry.
func runRemoveWithExecutor(ctx context.Context, removeArgs []string, removeAll, removeDryRun *bool, removeSchema, removeOnly *string, removeForce, removeJSON *bool, executor *exec.Executor, facts *platform.Facts) error {
	unlockMutations, err := holdHostMutations(ctx, *removeDryRun)
	if err != nil {
		return err
	}
	defer unlockMutations()

	st, ls, err := loadRemoveState(ctx, *removeDryRun)
	if err != nil {
		return err
	}
	if ls != nil {
		defer func() { _ = ls.Close() }()
	}

	schemaTools, schemaAURHelper, err := loadRemoveSchemaTools(*removeSchema)
	if err != nil {
		return err
	}

	sess := &removeSession{
		ctx:              ctx,
		runner:           run.OSExecRunner{},
		executor:         executor,
		state:            st,
		schemaTools:      schemaTools,
		schemaAURHelper:  schemaAURHelper,
		clan:             platform.ResolveFamily(facts),
		dryRun:           *removeDryRun,
		requestedRemoval: collectRemovalTargets(st, removeAll, removeOnly, removeArgs),
		removedThisRun:   make(map[string]bool),
	}

	proceed, err := confirmRemoveAll(removeAll, removeForce)
	if err != nil || !proceed {
		return err
	}

	hadFailure, err := sess.removeRequestedTools(removeAll, removeOnly, removeArgs)
	if err != nil {
		return err
	}

	if err := persistRemoveState(ls, *removeDryRun); err != nil {
		return err
	}
	if !*removeDryRun {
		recordRemoveJournal("remove", sess.schemaTools, sess.removedThisRun, sess.requestedRemoval, sess.state.Tools)
	}

	if *removeJSON {
		payload := removeMachineResult{
			DryRun:  *removeDryRun,
			Removed: sortedBoolKeys(sess.removedThisRun),
			Failed:  missingBoolKeys(sess.requestedRemoval, sess.removedThisRun),
		}
		if err := writeMachineOutput(os.Stdout, "remove", payload); err != nil {
			return exitWithCode(3)
		}
	}

	if hadFailure {
		return exitWithCode(1)
	}
	return nil
}

type removeMachineResult struct {
	DryRun  bool     `json:"dry_run"`
	Removed []string `json:"removed"`
	Failed  []string `json:"failed"`
}

func sortedBoolKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func missingBoolKeys(all, done map[string]bool) []string {
	keys := make([]string, 0)
	for key := range all {
		if !done[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// validateRemoveFlags rejects mutually exclusive flag combinations.
func validateRemoveFlags(removeAll *bool, removeOnly *string) error {
	if *removeAll && *removeOnly != "" {
		log.Default.Error("cannot use both --all and --only")
		return exitWithCode(2)
	}
	return nil
}

// loadRemoveState loads removal state. Dry-run uses an unlocked read so it
// neither creates a lock file nor rewrites state; atomic state writes ensure
// that read still observes a complete state file. Real removals take the lock.
func loadRemoveState(ctx context.Context, dryRun bool) (*state.State, *state.LockedState, error) {
	if dryRun {
		st, err := state.Load()
		if err != nil {
			log.Default.Error("load state", "error", err)
			return nil, nil, exitWithCode(3)
		}
		return st, nil, nil
	}
	ls, err := state.LoadLockedContext(ctx)
	if err != nil {
		log.Default.Error("load state", "error", err)
		return nil, nil, exitWithCode(3)
	}
	return ls.State(), ls, nil
}

// loadRemoveSchemaTools optionally loads schema tools for validation.
// An empty path disables validation and returns a nil map.
func loadRemoveSchemaTools(schemaPath string) (map[string]*config.Tool, string, error) {
	if schemaPath == "" {
		return nil, "", nil
	}
	s, _, _, err := loadSchema(schemaPath)
	if err != nil {
		return nil, "", presentSchemaLoadErrorFor("remove", err, false)
	}
	return s.Tools, s.Defaults.AurHelper, nil
}

// gatherRemoveFacts resolves the real distro clan from OS facts. The caller
// applies the resulting native adapter only to its executor; on failure the
// bootstrap adapter remains available for its existing PATH-probing fallback.
func gatherRemoveFacts() *platform.Facts {
	if facts, err := platform.GatherFacts(run.OSExecRunner{}); err == nil {
		return facts
	} else {
		log.Default.Warn("could not gather OS facts; falling back to PATH-probing for native manager detection", "error", err)
		return nil
	}
}

// collectRemovalTargets builds the set of tools scheduled for removal from
// --all, --only, or the positional args. Pure: no I/O, no logging.
func collectRemovalTargets(st *state.State, removeAll *bool, removeOnly *string, removeArgs []string) map[string]bool {
	requestedRemoval := make(map[string]bool)
	switch {
	case *removeAll:
		for toolName := range st.Tools {
			requestedRemoval[toolName] = true
		}
	case *removeOnly != "":
		requestedRemoval[*removeOnly] = true
	default:
		for _, toolName := range removeArgs {
			requestedRemoval[toolName] = true
		}
	}
	return requestedRemoval
}

// resolveRemover maps a tool's recorded install method to the adapter that
// can remove it. Falls back to Method when MethodKind is empty (explicitly
// constructed current-format state). Returns removable=false for the
// manual-remove-required paths: unknown adapter or no remove support.
func (s *removeSession) resolveRemover(toolName string, toolState state.ToolState) (exec.AdapterV2, string, bool) {
	adapter, methodKind, found := s.lookupRemovalAdapter(toolName, toolState)
	if !found {
		return nil, methodKind, false
	}
	if !adapter.CanRemove() {
		log.Default.Warn("manual remove required", "tool", toolName, "method", toolState.Method, "methodKind", methodKind)
		return nil, methodKind, false
	}
	return adapter, methodKind, true
}

func (s *removeSession) lookupRemovalAdapter(toolName string, toolState state.ToolState) (exec.AdapterV2, string, bool) {
	methodKind := toolState.MethodKind
	if methodKind == "" {
		methodKind = toolState.Method // fallback for explicitly constructed current-format state
	}
	if methodKind == "aur" {
		provider := strings.TrimSpace(toolState.Provider)
		if provider == "" {
			provider = strings.TrimSpace(s.schemaAURHelper)
		}
		if provider == "" {
			log.Default.Warn("AUR provider is unknown; provide the original schema or state with provider metadata", "tool", toolName)
			return nil, methodKind, false
		}
		exec.WithAdapters(ecosystem.NewAURAdapter(provider))(s.executor)
	}
	adapter := s.executor.LookupAdapter(methodKind)
	if adapter == nil {
		log.Default.Warn("adapter not found for method", "tool", toolName, "method", toolState.Method, "methodKind", methodKind)
		log.Default.Warn("manual remove required", "tool", toolName)
		return nil, methodKind, false
	}
	return adapter, methodKind, true
}

type verifiedRemovalTarget struct {
	tool         *config.Tool
	method       *config.MethodCandidate
	resolvedPlan *plan.ResolvedInstallPlan
	verification plan.VerificationResult
}

func (s *removeSession) verifyRemovalTarget(ctx context.Context, toolName string, toolState state.ToolState) (verifiedRemovalTarget, error) {
	methodKind := toolState.MethodKind
	if methodKind == "" {
		methodKind = toolState.Method
	}
	tool := &config.Tool{Name: toolName}
	method := &config.MethodCandidate{Kind: methodKind, Label: toolState.Method, Config: toolState.Config, OwnsArchivePayload: toolState.ArchivePayloadOwned()}
	if schemaTool := s.schemaTools[toolName]; schemaTool != nil {
		tracked, err := findStateMethodCandidate(schemaTool, toolState)
		if err != nil {
			return verifiedRemovalTarget{}, err
		}
		*tool = *schemaTool
		// State owns the installed config; the schema candidate still supplies
		// typed metadata the state does not persist: secret references,
		// sources, distribution selection, and conditions used to resolve the
		// same variant that was installed.
		methodCopy := *tracked
		method = &methodCopy
		method.OwnsArchivePayload = toolState.ArchivePayloadOwned()
		if toolState.Config != nil {
			method.Config = toolState.Config
		}
	}
	if methodKind == "" || method.Kind == "" {
		return verifiedRemovalTarget{}, fmt.Errorf("tracked method kind is required")
	}
	if s.executor == nil {
		return verifiedRemovalTarget{}, fmt.Errorf("removal verifier is unavailable")
	}
	returnedPlan, verification, err := s.executor.ResolveAndVerifyCandidate(ctx, tool, method, s.clan)
	if err != nil {
		return verifiedRemovalTarget{}, err
	}
	if returnedPlan == nil {
		return verifiedRemovalTarget{}, fmt.Errorf("resolved removal target is missing")
	}
	return verifiedRemovalTarget{
		tool:         tool,
		method:       method,
		resolvedPlan: returnedPlan,
		verification: verification,
	}, nil
}

// findOwnedResource returns the ownership record for a shared resource.
func (s *removeSession) findOwnedResource(resource plan.ResourceIdentity) (plan.OwnedResourceState, bool) {
	for _, owned := range s.state.OwnedResources {
		if owned.Resource == resource {
			return owned, true
		}
	}
	return plan.OwnedResourceState{}, false
}

// prerequisiteDependents returns the tracked tools still depending on the
// prerequisite helper behind toolName, or nil when toolName is not a helper.
func (s *removeSession) prerequisiteDependents(toolName string) ([]string, error) {
	resource, err := plan.PrerequisiteResource(toolName)
	if err != nil {
		return nil, err
	}
	owned, ok := s.findOwnedResource(resource)
	if !ok {
		return nil, nil
	}
	return append([]string(nil), owned.Dependents...), nil
}

// prerequisiteBlockers returns the dependents that block removal: tools still
// depending on toolName that are not themselves scheduled for removal.
func (s *removeSession) prerequisiteBlockers(toolName string) ([]string, error) {
	dependents, err := s.prerequisiteDependents(toolName)
	if err != nil {
		return nil, err
	}
	var blockers []string
	for _, dependent := range dependents {
		if !s.requestedRemoval[dependent] {
			blockers = append(blockers, dependent)
		}
	}
	return blockers, nil
}

// finalizeRemovedPrerequisite drops the zero-ref depengine-owned ownership
// record left behind for an explicitly removed prerequisite helper.
func (s *removeSession) finalizeRemovedPrerequisite(toolName string) error {
	resource, err := plan.PrerequisiteResource(toolName)
	if err != nil {
		return err
	}
	owned, ok := s.findOwnedResource(resource)
	if !ok || owned.Ownership != plan.OwnershipDepengine || owned.RefCount() != 0 {
		return nil
	}
	next, err := plan.FinalizeReleasedResource(plan.ResourceReleaseDecision{
		Updated:   s.state.OwnedResources,
		Removable: []plan.ResourceIdentity{resource},
	}, resource)
	if err != nil {
		return err
	}
	s.state.OwnedResources = next
	return nil
}

// invokeRemover runs the adapter's Remove for one tool and records success.
func (s *removeSession) invokeRemover(ctx context.Context, toolName string, toolState state.ToolState, target verifiedRemovalTarget, automatic bool) bool {
	if err := s.executor.RemoveResolvedCandidate(ctx, s.runner, target.tool, target.method, target.resolvedPlan); err != nil {
		log.Default.Error("remove failed", "tool", toolName, "error", err)
		return false
	}
	if automatic {
		log.Default.Info("removed unreferenced prerequisite", "tool", toolName, "method", toolState.Method)
	} else {
		log.Default.Info("removed", "tool", toolName, "method", toolState.Method)
	}
	s.removedThisRun[toolName] = true
	return true
}

// releaseOwnedResources releases the removed tool's owned resources and
// projects the updated ownership snapshot. On failure the tool entry is
// dropped (removal itself succeeded) and the caller fails closed.
func (s *removeSession) releaseOwnedResources(toolName string) (plan.ResourceReleaseDecision, bool) {
	release, err := plan.ReleaseDependentResources(s.state.OwnedResources, toolName)
	if err != nil {
		log.Default.Error("release owned resources", "tool", toolName, "error", err)
		delete(s.state.Tools, toolName)
		return plan.ResourceReleaseDecision{}, false
	}
	s.state.OwnedResources = release.Updated
	return release, true
}

// cleanupReleasedSources removes owned sources released by a tool removal and
// drops the tool entry. Source cleanup failures retain state for retry.
func (s *removeSession) cleanupReleasedSources(ctx context.Context, toolName string, release plan.ResourceReleaseDecision) bool {
	nextOwned, sourceCleanupErr := source.NewManager(run.OSExecRunner{}, false).CleanupReleasedSources(ctx, release)
	s.state.OwnedResources = nextOwned
	delete(s.state.Tools, toolName)

	if sourceCleanupErr != nil {
		log.Default.Error("owned source cleanup failed; retaining state for retry", "tool", toolName, "error", sourceCleanupErr)
		return false
	}
	return true
}

// reportUnimplementedResourceKinds warns about released resource kinds with
// no automated cleanup; their zero-ref state is retained.
func (s *removeSession) reportUnimplementedResourceKinds(toolName string, release plan.ResourceReleaseDecision) {
	for _, resource := range release.Removable {
		if resource.Kind != plan.ResourceSource && resource.Kind != plan.ResourcePrerequisite {
			log.Default.Warn("owned resource cleanup not implemented; retaining zero-ref state", "tool", toolName, "kind", resource.Kind, "resource", resource.Key)
		}
	}
}

// removeTrackedTool removes one state-tracked tool plus its now-unreferenced
// owned prerequisites. Automatic removals skip root-requested tools (they
// stay until explicitly removed).
func (s *removeSession) removeTrackedTool(ctx context.Context, toolName string, automatic bool) bool {
	toolState, exists := s.state.Tools[toolName]
	if !exists {
		return s.removedThisRun[toolName]
	}
	if toolState.ObservedOnly {
		log.Default.Error("cannot remove externally observed tool; depengine did not install it (use 'depengine forget <tool>' to drop observation without touching the host)", "tool", toolName)
		return false
	}
	if blockers := sharedPackageTargetBlockers(s.state.Tools, toolName); len(blockers) != 0 {
		log.Default.Error("cannot remove potentially shared package target; other tracked tools refer to the same method and package (inspect and resolve aliases explicitly; 'depengine forget <alias>' drops metadata only)", "tool", toolName, "other_tools", blockers)
		return false
	}
	// A schema, when supplied, is the only source of typed reference names:
	// persisted ownership and tool state deliberately exclude them.
	ctx = removeToolContext(ctx, s.schemaTools[toolName])
	if automatic && toolState.RootRequested {
		return true
	}

	remover, methodKind, found := s.lookupRemovalAdapter(toolName, toolState)
	if !found {
		return false
	}
	target, err := s.verifyRemovalTarget(ctx, toolName, toolState)
	if err != nil {
		log.Default.Error("verify removal target", "tool", toolName, "error", err)
		return false
	}
	switch target.verification.State {
	case plan.StateSatisfied:
		if !remover.CanRemove() {
			log.Default.Warn("manual remove required", "tool", toolName, "method", toolState.Method, "methodKind", methodKind)
			return false
		}
		if !s.invokeRemover(ctx, toolName, toolState, target, automatic) {
			return false
		}
	case plan.StateAbsent:
		log.Default.Warn("tracked target already absent; releasing state and ownership", "tool", toolName)
		s.removedThisRun[toolName] = true
	case plan.StateDrifted, plan.StateUnknown, plan.StateBroken:
		log.Default.Error("cannot safely remove target with unverified identity or presence; if it changed outside depengine, run 'depengine forget <tool>' and clean up manually", "tool", toolName, "state", target.verification.State, "detail", target.verification.Detail)
		return false
	default:
		log.Default.Error("invalid target verification state", "tool", toolName, "state", target.verification.State)
		return false
	}

	release, ok := s.releaseOwnedResources(toolName)
	if !ok {
		return false
	}

	ok = s.cleanupReleasedSources(ctx, toolName, release)
	if err := s.finalizeRemovedPrerequisite(toolName); err != nil {
		log.Default.Error("finalize prerequisite ownership", "tool", toolName, "error", err)
		ok = false
	}
	if !s.cleanupReleasedPrerequisites(ctx, toolName, release) {
		ok = false
	}
	s.reportUnimplementedResourceKinds(toolName, release)
	return ok
}

func removeToolContext(ctx context.Context, tool *config.Tool) context.Context {
	if tool == nil {
		return ctx
	}
	var names []string
	appendRef := func(ref *config.SecretReference) {
		if ref != nil && ref.Provider == "env" && ref.Name != "" {
			names = append(names, ref.Name)
		}
	}
	for _, method := range tool.Methods {
		if method == nil {
			continue
		}
		appendRef(method.SecretRef)
		appendRef(method.ChecksumSecretRef)
		appendRef(method.SignatureSecretRef)
		for i := range method.Sources {
			appendRef(method.Sources[i].SecretRef)
		}
	}
	return run.WithOmittedEnv(ctx, names...)
}

// cleanupReleasedPrerequisites garbage-collects depengine-owned prerequisites
// left with zero references by a removal. Explicitly scheduled tools are
// left for their own visit so --all ordering never reports a later explicit
// visit as a failure; root-requested helpers are retained.
func (s *removeSession) cleanupReleasedPrerequisites(ctx context.Context, ownerName string, release plan.ResourceReleaseDecision) bool {
	ok := true
	for _, resource := range release.Removable {
		if resource.Kind != plan.ResourcePrerequisite {
			continue
		}
		helperName, err := plan.PrerequisiteToolName(resource)
		if err != nil {
			log.Default.Error("decode owned prerequisite", "tool", ownerName, "resource", resource.Key, "error", err)
			ok = false
			continue
		}

		owned, stillTracked := s.findOwnedResource(resource)
		if !stillTracked {
			continue
		}
		if owned.Ownership != plan.OwnershipDepengine || owned.RefCount() != 0 {
			log.Default.Error("owned prerequisite changed before cleanup", "tool", ownerName, "prerequisite", helperName)
			ok = false
			continue
		}

		if s.removedThisRun[helperName] {
			next, err := plan.FinalizeReleasedResource(plan.ResourceReleaseDecision{
				Updated:   s.state.OwnedResources,
				Removable: []plan.ResourceIdentity{resource},
			}, resource)
			if err != nil {
				log.Default.Error("finalize removed prerequisite", "tool", ownerName, "prerequisite", helperName, "error", err)
				ok = false
				continue
			}
			s.state.OwnedResources = next
			continue
		}

		// Explicit removals own their ordering. In particular, --all must not
		// recursively delete a tool and then report its later explicit visit as
		// a failure merely because map iteration happened to see its owner first.
		if s.requestedRemoval[helperName] {
			continue
		}

		helperState, exists := s.state.Tools[helperName]
		if !exists {
			// The helper was forgotten or never tracked, so depengine has no target
			// to verify. Retaining the zero-ref record is the only safe action; the
			// requested owner removal still succeeded.
			log.Default.Warn("owned prerequisite is not tracked; retaining zero-ref state (run 'depengine forget <prerequisite>' to drop the record)", "tool", ownerName, "prerequisite", helperName)
			continue
		}
		if helperState.RootRequested {
			log.Default.Info("retaining prerequisite requested as root", "tool", ownerName, "prerequisite", helperName)
			continue
		}
		if !s.removeTrackedTool(ctx, helperName, true) {
			log.Default.Error("owned prerequisite cleanup failed; retaining state for retry", "tool", ownerName, "prerequisite", helperName)
			ok = false
		}
	}
	return ok
}

// planDryRunRemoval renders what a real removal would do without touching
// the system or state. Read-only: resolver lookup plus ownership planning.
func (s *removeSession) planDryRunRemoval(toolName string, toolState state.ToolState) bool {
	if toolState.ObservedOnly {
		log.Default.Error("cannot remove externally observed tool; depengine did not install it (use 'depengine forget <tool>' to drop observation without touching the host)", "tool", toolName)
		return false
	}
	if blockers := sharedPackageTargetBlockers(s.state.Tools, toolName); len(blockers) != 0 {
		log.Default.Error("cannot plan removal of potentially shared package target; other tracked tools refer to the same method and package", "tool", toolName, "other_tools", blockers)
		return false
	}
	remover, methodKind, found := s.lookupRemovalAdapter(toolName, toolState)
	if !found {
		return false
	}
	target, err := s.verifyRemovalTarget(s.ctx, toolName, toolState)
	if err != nil {
		log.Default.Error("verify removal target", "tool", toolName, "error", err)
		return false
	}
	switch target.verification.State {
	case plan.StateSatisfied:
		if !remover.CanRemove() {
			log.Default.Warn("manual remove required", "tool", toolName, "method", toolState.Method, "methodKind", methodKind)
			return false
		}
		log.Default.Info("would remove", "tool", toolName, "method", toolState.Method)
	case plan.StateAbsent:
		log.Default.Info("target already absent; would release tracked ownership/resources", "tool", toolName, "method", toolState.Method)
	case plan.StateDrifted, plan.StateUnknown, plan.StateBroken:
		log.Default.Error("cannot plan removal with unverified identity or presence; if it changed outside depengine, run 'depengine forget <tool>' and clean up manually", "tool", toolName, "state", target.verification.State, "detail", target.verification.Detail)
		return false
	default:
		log.Default.Error("invalid target verification state", "tool", toolName, "state", target.verification.State)
		return false
	}
	release, err := plan.ReleaseDependentResources(s.state.OwnedResources, toolName)
	if err != nil {
		log.Default.Error("plan owned resource release", "tool", toolName, "error", err)
		return false
	}
	for _, resource := range release.Removable {
		switch resource.Kind {
		case plan.ResourceSource:
			sourceConfig, err := source.FromResourceIdentity(resource)
			if err != nil {
				log.Default.Error("decode owned source", "tool", toolName, "resource", resource.Key, "error", err)
				return false
			}
			log.Default.Info("would remove owned source", "tool", toolName, "kind", sourceConfig.Kind, "source", sourceConfig.Name)
		case plan.ResourcePrerequisite:
			helperName, err := plan.PrerequisiteToolName(resource)
			if err != nil {
				log.Default.Error("decode owned prerequisite", "tool", toolName, "resource", resource.Key, "error", err)
				return false
			}
			helperState, tracked := s.state.Tools[helperName]
			switch {
			case tracked && helperState.RootRequested:
				log.Default.Info("would retain prerequisite requested as root", "tool", toolName, "prerequisite", helperName)
			case !tracked:
				log.Default.Info("prerequisite is not tracked; would retain zero-ref ownership record", "tool", toolName, "prerequisite", helperName)
			case s.requestedRemoval[helperName]:
				log.Default.Info("prerequisite is also explicitly scheduled for removal", "tool", toolName, "prerequisite", helperName)
			default:
				log.Default.Info("would remove owned prerequisite", "tool", toolName, "prerequisite", helperName)
			}
		default:
			log.Default.Info("would release owned resource", "tool", toolName, "kind", resource.Kind, "resource", resource.Key, "cleanup", "retained")
		}
	}
	return true
}

// removeSingleTool removes one explicitly requested tool: schema warning,
// tracked-state check, dependent blockers, then dry-run planning or a real
// timed removal.
func (s *removeSession) removeSingleTool(toolName string) bool {
	// If schema is loaded, validate tool exists (warn but continue).
	if s.schemaTools != nil {
		if _, ok := s.schemaTools[toolName]; !ok {
			log.Default.Warn("tool not found in schema, removing from state anyway", "tool", toolName)
		}
	}

	toolState, ok := s.state.Tools[toolName]
	if !ok {
		if s.removedThisRun[toolName] {
			return true
		}
		log.Default.Warn("tool not installed, nothing to remove", "tool", toolName)
		return false
	}

	blockers, err := s.prerequisiteBlockers(toolName)
	if err != nil {
		log.Default.Error("inspect prerequisite dependents", "tool", toolName, "error", err)
		return false
	}
	if len(blockers) > 0 {
		log.Default.Error("tool is still required by tracked tools", "tool", toolName, "dependents", strings.Join(blockers, ","))
		return false
	}

	if s.dryRun {
		return s.planDryRunRemoval(toolName, toolState)
	}

	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
	defer cancel()
	return s.removeTrackedTool(ctx, toolName, false)
}

// confirmRemoveAll gates --all removals behind an interactive confirmation
// unless --force is given. Returns proceed=false with a nil error when the
// user aborts at the prompt.
func confirmRemoveAll(removeAll, removeForce *bool) (bool, error) {
	return confirmRemoveAllWith(removeAll, removeForce, isInteractive(), os.Stdin)
}

func confirmRemoveAllWith(removeAll, removeForce *bool, interactive bool, input io.Reader) (bool, error) {
	if !*removeAll || *removeForce {
		return true, nil
	}
	if !interactive {
		log.Default.Error("stdin is not a terminal; use --force to confirm, or run in an interactive terminal")
		return false, exitWithCode(2)
	}
	fmt.Fprint(os.Stderr, "WARNING: This will remove ALL installed tools tracked by depengine.\nAre you sure? [y/N] ")
	if !confirmationAccepted(input) {
		fmt.Fprintln(os.Stderr, "Aborted.")
		return false, nil
	}
	return true, nil
}

// removeRequestedTools dispatches the removal loop over --all, --only, or
// the positional args. Returns hadFailure=true when any tool failed; a
// missing target entirely is a usage error.
func (s *removeSession) removeRequestedTools(removeAll *bool, removeOnly *string, removeArgs []string) (bool, error) {
	hadFailure := false

	switch {
	case *removeAll:
		for toolName := range s.state.Tools {
			if !s.removeSingleTool(toolName) {
				hadFailure = true
			}
		}
	case *removeOnly != "":
		if !s.removeSingleTool(*removeOnly) {
			hadFailure = true
		}
	case len(removeArgs) > 0:
		for _, toolName := range removeArgs {
			if !s.removeSingleTool(toolName) {
				hadFailure = true
			}
		}
	default:
		log.Default.Error("usage: depengine remove [--all | --only=<tool> | <tool>...] [--schema=<path>]")
		return false, exitWithCode(1)
	}
	return hadFailure, nil
}

// persistRemoveState saves the locked state after a real removal run.
// Dry-runs never write; the lock is nil there.
func persistRemoveState(ls *state.LockedState, dryRun bool) error {
	if dryRun {
		return nil
	}
	if err := ls.Save(); err != nil {
		log.Default.Error("failed to update state", "error", err)
		return exitWithCode(3)
	}
	return nil
}

func isInteractive() bool {
	fi, _ := os.Stdin.Stat()
	return fi != nil && fi.Mode()&os.ModeCharDevice != 0
}
