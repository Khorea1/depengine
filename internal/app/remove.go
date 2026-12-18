package app

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// newRemoveCmd builds `depengine remove`.
func newRemoveCmd() *cobra.Command {
	removeAll := new(bool)
	removeDryRun := new(bool)
	removeSchema := new(string)
	removeManifest := new(string)
	removeOnly := new(string)
	removeForce := new(bool)
	removeQuiet := new(bool)
	removeJSON := new(bool)
	removeFormat := new(string)

	cmd := &cobra.Command{
		Use:     "remove [tool...]",
		Aliases: []string{"rm", "uninstall"},
		Short:   ifPT("Remover ferramentas do sistema", "Remove tools from the system"),
		Long:    ifPT("Observa o alvo rastreado antes da remoção. Alvos comprovadamente ausentes liberam state e ownership; ferramentas apenas observadas externamente, assim como estados drifted, unknown ou broken, não são removidas. Se a instalação mudou fora do depengine, use 'depengine forget' para largar o rastreamento e limpe manualmente.\n\nQuando outra ferramenta rastreada declara o mesmo tipo de método e pacote, a remoção é recusada para preservar um pacote possivelmente compartilhado. Com --all, ferramentas recusadas não abortam a execução: as demais continuam sendo removidas, os registros recusados permanecem intactos e o comando termina com código diferente de zero.\n\nCom --schema, --all libera apenas registros criados por esse schema; registros de outros projetos e registros legados sem dono gravado são preservados e reportados. A remoção explícita de uma ferramenta sob um schema recusa um registro de outro schema, a menos que o schema atual declare essa ferramenta; registros legados sem dono mantêm o comportamento anterior.\n\nRecusa toda remoção enquanto houver uma tentativa de instalação ou journal de preparação ou substituição pendente neste state root. --force não contorna a proteção; --dry-run permanece disponível.", "Observes the tracked target before removal. Proven-absent targets release state and ownership; externally observed tools and drifted, unknown or broken observations preserve state and fail. If the installation changed outside depengine, use 'depengine forget' to drop tracking and clean up manually.\n\nWhen another tracked tool declares the same method kind and package, removal is refused so a possibly shared package is preserved. With --all, refused tools do not abort the run: unrelated tools are still removed, the refused records stay intact, and the command exits non-zero.\n\nWith --schema, --all only releases records that schema created; records from other projects and legacy records without a recorded owner are preserved and reported. An explicit single-tool removal under a schema refuses a record owned by a different schema unless that schema declares the tool, and legacy records without an owner keep their previous behavior.\n\nRefuses all removals while an install attempt or preparation or replacement journal is unresolved in this state root. --force does not bypass the guard; --dry-run remains available."),
		Example: `  depengine remove bat                  # remove one tool
  depengine remove bat lsd --dry-run    # preview the removal
  depengine remove --all --dry-run       # inspect tracked targets and removal checks`,
		GroupID: groupManage,
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(removeFormat, removeJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runRemove(cmd.Context(), args, removeAll, removeDryRun, removeSchema, removeManifest, removeOnly, removeForce, removeQuiet, removeJSON)
		},
	}
	f := cmd.Flags()
	f.BoolVar(removeAll, "all", false, "remove all tools")
	f.BoolVar(removeDryRun, "dry-run", false, "show what would be removed")
	f.StringVar(removeSchema, "schema", "", "path to project schema (.toml or .lua) (optional, for validation)")
	f.StringVar(removeManifest, "manifest", "", "path to personal manifest (requires --schema)")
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
	schemaOwner      string
	schemaAURHelper  string
	dryRun           bool
	requestedRemoval map[string]bool
	removedThisRun   map[string]bool
}

// runRemove validates flags and configures a run-scoped executor before
// delegating the state, selection, removal, ownership, and persistence flow.
func runRemove(ctx context.Context, removeArgs []string, removeAll, removeDryRun *bool, removeSchema, removeManifest, removeOnly *string, removeForce, removeQuiet, removeJSON *bool) error {
	if err := validateRemoveFlags(removeAll, removeOnly); err != nil {
		return err
	}
	if *removeManifest != "" && *removeSchema == "" {
		fmt.Fprintln(os.Stderr, "error: --manifest requires --schema")
		return exitWithCode(2)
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
	return runRemoveWithExecutor(ctx, removeOptions{args: removeArgs, all: removeAll, dryRun: removeDryRun, schema: removeSchema, manifest: *removeManifest, only: removeOnly, force: removeForce, json: removeJSON, executor: executor, facts: facts})
}

// removeOptions is the resolved input for the removal flow.
type removeOptions struct {
	args     []string
	all      *bool
	dryRun   *bool
	schema   *string
	manifest string
	only     *string
	force    *bool
	json     *bool
	executor *exec.Executor
	facts    *platform.Facts
}

// runRemoveWithExecutor runs the complete state-driven removal flow using the
// supplied executor. Keeping executor construction outside this seam lets
// in-process callers inject adapters without changing the process registry.
func runRemoveWithExecutor(ctx context.Context, opts removeOptions) error {
	unlockMutations, err := holdHostMutations(ctx, *opts.dryRun)
	if err != nil {
		return err
	}
	defer unlockMutations()

	st, ls, err := loadRemoveState(ctx, *opts.dryRun)
	if err != nil {
		return err
	}
	if ls != nil {
		defer func() { _ = ls.Close() }()
	}

	if !*opts.dryRun {
		if err := destructiveRecoveryError(st); err != nil {
			log.Default.Error("pending recovery", "error", err)
			return exitWithCode(3)
		}
	}

	schemaTools, schemaAURHelper, err := loadRemoveSchemaTools(*opts.schema, opts.manifest)
	if err != nil {
		return err
	}

	schemaOwner := ""
	if *opts.schema != "" {
		schemaOwner = state.CanonicalSchemaPath(*opts.schema)
	}
	sess := &removeSession{
		ctx:              ctx,
		runner:           run.OSExecRunner{},
		executor:         opts.executor,
		state:            st,
		schemaTools:      schemaTools,
		schemaOwner:      schemaOwner,
		schemaAURHelper:  schemaAURHelper,
		clan:             platform.ResolveFamily(opts.facts),
		dryRun:           *opts.dryRun,
		requestedRemoval: collectRemovalTargets(st, opts.all, opts.only, opts.args, schemaOwner),
		removedThisRun:   make(map[string]bool),
	}
	if *opts.all && schemaOwner != "" {
		if preserved := preservedByOwnership(st, sess.requestedRemoval, schemaOwner); len(preserved) > 0 {
			log.Default.Warn("preserving tools tracked by other schemas or without recorded ownership", "scope", schemaOwner, "tools", strings.Join(preserved, ", "))
		}
	}
	proceed, err := confirmRemoveAllPreviewWith(opts.all, opts.force, *opts.json, isInteractive(), os.Stdin, os.Stderr, st, sess.requestedRemoval, *opts.dryRun)
	if err != nil || !proceed {
		return err
	}

	hadFailure, err := sess.removeRequestedTools(opts.all, opts.only, opts.args)
	if err != nil {
		return err
	}

	if err := persistRemoveState(ls, *opts.dryRun); err != nil {
		return err
	}
	if !*opts.dryRun {
		recordRemoveJournal("remove", sess.schemaTools, sess.removedThisRun, sess.requestedRemoval, sess.state.Tools)
	}

	if *opts.json {
		payload := removeMachineResult{
			DryRun:  *opts.dryRun,
			Removed: sortedBoolKeys(sess.removedThisRun),
			Failed:  missingBoolKeys(sess.requestedRemoval, sess.removedThisRun),
		}
		if err := writeMachineOutput(os.Stdout, "remove", payload); err != nil {
			return exitWithCode(3)
		}
	}

	if hadFailure && *opts.all && !*opts.json && !*opts.dryRun {
		log.Default.Warn("bulk removal incomplete; successful changes were retained and failed targets remain tracked where possible", "completed", strings.Join(sortedBoolKeys(sess.removedThisRun), ", "), "not_completed", strings.Join(missingBoolKeys(sess.requestedRemoval, sess.removedThisRun), ", "))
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
func loadRemoveSchemaTools(schemaPath, manifestPath string) (map[string]*config.Tool, string, error) {
	if schemaPath == "" {
		return nil, "", nil
	}
	project, err := loadProject(schemaPath, projectLoadOptions{ManifestPath: manifestPath})
	if err != nil {
		return nil, "", presentSchemaLoadErrorFor("remove", err, false)
	}
	project.presentWarnings("")
	return project.Schema.Tools, project.Schema.Defaults.AurHelper, nil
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
func collectRemovalTargets(st *state.State, removeAll *bool, removeOnly *string, removeArgs []string, schemaOwner string) map[string]bool {
	requestedRemoval := make(map[string]bool)
	switch {
	case *removeAll:
		for toolName, tracked := range st.Tools {
			// A schema-scoped bulk removal only releases records this schema
			// created. Legacy records (no owner) and other projects' records
			// are preserved rather than guessed at.
			if schemaOwner != "" && state.CanonicalSchemaPath(tracked.OwnerSchemaPath) != schemaOwner {
				continue
			}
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

// preservedByOwnership lists tracked tools that a schema-scoped bulk removal
// deliberately leaves alone, so the operator sees what was not targeted.
func preservedByOwnership(st *state.State, requested map[string]bool, schemaOwner string) []string {
	var preserved []string
	for toolName, tracked := range st.Tools {
		if requested[toolName] {
			continue
		}
		if state.CanonicalSchemaPath(tracked.OwnerSchemaPath) != schemaOwner {
			preserved = append(preserved, toolName)
		}
	}
	sort.Strings(preserved)
	return preserved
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
	var returnedPlan *plan.ResolvedInstallPlan
	var verification plan.VerificationResult
	var err error
	if url, ok := method.Config["url"].(string); method.Kind == "github" && ok && url != "" {
		declared := *method
		declared.Config = maps.Clone(method.Config)
		delete(declared.Config, "url")
		returnedPlan, err = exec.CandidatePlanIntent(tool, &declared)
		if err == nil {
			artifact := plan.Artifact{URL: url}
			artifact.Checksum, _ = method.Config["checksum"].(string)
			artifact.ChecksumURL, _ = method.Config["checksum_url"].(string)
			artifact.ChecksumFileFormat, _ = method.Config["checksum_file_format"].(string)
			artifact.SignatureURL, _ = method.Config["signature_url"].(string)
			artifact.SigningKey, _ = method.Config["signing_key"].(string)
			returnedPlan.Artifacts = []plan.Artifact{artifact}
			verification, err = s.executor.VerifyResolvedCandidate(ctx, tool, method, returnedPlan)
		}
	} else {
		returnedPlan, verification, err = s.executor.ResolveAndVerifyCandidate(ctx, tool, method, s.clan)
	}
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
func (s *removeSession) invokeRemover(ctx context.Context, toolName string, toolState state.ToolState, target verifiedRemovalTarget) bool {
	if err := s.executor.RemoveResolvedCandidate(ctx, s.runner, target.tool, target.method, target.resolvedPlan); err != nil {
		log.Default.Error("remove failed", "tool", toolName, "error", err)
		return false
	}
	log.Default.Info("removed", "tool", toolName, "method", toolState.Method)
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

func (s *removeSession) reportRetainedResources(toolName string, release plan.ResourceReleaseDecision) {
	for _, resource := range release.Removable {
		if resource.Kind != plan.ResourcePrerequisite {
			log.Default.Info("retaining released resource; inspect the responsible manager before removing it", "tool", toolName, "kind", resource.Kind, "resource", resource.Key)
		}
	}
}

func (s *removeSession) removeTrackedTool(ctx context.Context, toolName string) bool {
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
	if toolState.OwnerSchemaPath == "" {
		log.Default.Error("cannot remove tool without recorded installation provenance; inspect the responsible package manager and use 'depengine forget <tool>' only to drop tracking", "tool", toolName)
		return false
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
		if !s.invokeRemover(ctx, toolName, toolState, target) {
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

	delete(s.state.Tools, toolName)
	if err := s.finalizeRemovedPrerequisite(toolName); err != nil {
		log.Default.Error("finalize prerequisite ownership", "tool", toolName, "error", err)
		ok = false
	}
	if !s.retainReleasedPrerequisites(toolName, release) {
		ok = false
	}
	s.reportRetainedResources(toolName, release)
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

func (s *removeSession) retainReleasedPrerequisites(ownerName string, release plan.ResourceReleaseDecision) bool {
	for _, resource := range release.Removable {
		if resource.Kind != plan.ResourcePrerequisite {
			continue
		}
		helperName, err := plan.PrerequisiteToolName(resource)
		if err != nil {
			log.Default.Error("decode owned prerequisite", "tool", ownerName, "resource", resource.Key, "error", err)
			return false
		}
		if s.removedThisRun[helperName] {
			next, err := plan.FinalizeReleasedResource(plan.ResourceReleaseDecision{
				Updated: s.state.OwnedResources, Removable: []plan.ResourceIdentity{resource},
			}, resource)
			if err != nil {
				log.Default.Error("finalize removed prerequisite", "tool", ownerName, "prerequisite", helperName, "error", err)
				return false
			}
			s.state.OwnedResources = next
		} else {
			log.Default.Info("retaining prerequisite; remove it explicitly if no longer needed", "tool", ownerName, "prerequisite", helperName)
		}
	}
	return true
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
	if toolState.OwnerSchemaPath == "" {
		log.Default.Error("cannot remove tool without recorded installation provenance; inspect the responsible package manager and use 'depengine forget <tool>' only to drop tracking", "tool", toolName)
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
			log.Default.Info("would retain package source; inspect the responsible manager before removing it", "tool", toolName, "resource", resource.Key)
		case plan.ResourcePrerequisite:
			helperName, err := plan.PrerequisiteToolName(resource)
			if err != nil {
				log.Default.Error("decode owned prerequisite", "tool", toolName, "resource", resource.Key, "error", err)
				return false
			}
			if s.requestedRemoval[helperName] {
				log.Default.Info("prerequisite is also explicitly scheduled for removal", "tool", toolName, "prerequisite", helperName)
			} else {
				log.Default.Info("would retain prerequisite; remove it explicitly if no longer needed", "tool", toolName, "prerequisite", helperName)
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

	if detail := s.crossProjectRemovalBlocker(toolName, toolState); detail != "" {
		log.Default.Error(detail)
		return false
	}
	if detail := s.crossStateRemovalBlocker(toolName, toolState); detail != "" {
		log.Default.Error(detail)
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
	return s.removeTrackedTool(ctx, toolName)
}

// crossProjectRemovalBlocker refuses an explicit removal issued from a schema
// that neither created the tracking record nor declares the tool. The recorded
// owner is provenance, not physical ownership: a tool declared by the current
// schema remains explicitly removable, and legacy records without an owner keep
// their previous behavior because there is no evidence to compare.
func (s *removeSession) crossProjectRemovalBlocker(toolName string, tracked state.ToolState) string {
	if s.schemaOwner == "" || tracked.OwnerSchemaPath == "" {
		return ""
	}
	if state.CanonicalSchemaPath(tracked.OwnerSchemaPath) == s.schemaOwner {
		return ""
	}
	if _, declared := s.schemaTools[toolName]; declared {
		return ""
	}
	return fmt.Sprintf("tool %q is tracked as installed by schema %s, not by the schema passed to this command; refusing to remove another project's record; run remove with that schema, or use 'depengine forget %s' only after resolving which project should stop tracking it", toolName, tracked.OwnerSchemaPath, toolName)
}

// crossStateRemovalBlocker refuses removal when a conflict or read error is found.
func (s *removeSession) crossStateRemovalBlocker(toolName string, tracked state.ToolState) string {
	detail, err := crossStateRemovalConflict(toolName, tracked, s.clan)
	if err != nil {
		return fmt.Sprintf("cannot verify other state roots for tool %q: %v; repair access to the registry and registered state files, then retry or inspect the responsible package manager", toolName, err)
	}
	return detail
}

// crossStateRemovalConflict is shared by remove and undo: both are destructive
// paths that must stop while another live state root still tracks the resource.
func crossStateRemovalConflict(toolName string, tracked state.ToolState, clan string) (string, error) {
	kind := tracked.MethodKind
	if kind == "" {
		kind = tracked.Method
	}
	pkg, _ := tracked.Config["pkg"].(string)
	if strings.TrimSpace(pkg) == "" {
		pkg = toolName
	}
	if strings.TrimSpace(kind) == "" || strings.TrimSpace(pkg) == "" {
		return "", nil
	}
	// AUR helpers and the deb method write a native package database, so a
	// record of either must be visible to a removal that names the database's
	// native method, and the other way around.
	otherState, otherSchema, found, err := state.ConflictingHostRootKinds(native.PackageDatabaseKinds(kind, clan), pkg)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	owner := otherSchema
	if owner == "" {
		owner = otherState
	}
	return fmt.Sprintf("tool %q installs %s package %q, which another depengine state root still tracks (%s, owner %s); uninstalling it here would break that project; remove it from that state root first (set its XDG_STATE_HOME), or run 'depengine forget %s' in that root only after confirming it no longer needs the package", toolName, kind, pkg, otherState, owner, toolName), nil
}

func renderRemoveAllTargets(w io.Writer, st *state.State, targets map[string]bool, dryRun bool) error {
	names := sortedBoolKeys(targets)
	if _, err := fmt.Fprintf(w, "Requested tracked targets (%d):\n", len(names)); err != nil {
		return err
	}
	for _, name := range names {
		tool := st.Tools[name]
		provenance := "recorded installation; ownership not yet verified"
		consequence := "unknown until identity and presence are verified"
		if tool.ObservedOnly {
			provenance = "externally observed"
			consequence = "refused: externally observed; tracking remains"
		} else if tool.OwnerSchemaPath == "" {
			provenance = "installation provenance unknown"
			consequence = "refused: no recorded installation provenance; tracking remains"
		}
		if _, err := fmt.Fprintf(w, "  %q: method=%q, provenance=%s, schema=%q; consequence=%s\n", name, tool.Method, provenance, tool.OwnerSchemaPath, consequence); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w, "Removal may uninstall verified targets or release tracking for targets confirmed absent; checks can refuse individual targets. Shared resources may be retained."); err != nil {
		return err
	}
	if dryRun {
		_, err := fmt.Fprintln(w, "Dry-run uses a state snapshot; targets and checks may change before a real removal.")
		return err
	}
	return nil
}

// confirmRemoveAllPreviewWith shows the targets before interactive confirmation.
func confirmRemoveAllPreviewWith(removeAll, removeForce *bool, jsonOutput, interactive bool, input io.Reader, output io.Writer, st *state.State, targets map[string]bool, dryRun bool) (bool, error) {
	if *removeAll && (!jsonOutput || (!*removeForce && interactive)) {
		if err := renderRemoveAllTargets(output, st, targets, dryRun); err != nil {
			return false, err
		}
	}
	return confirmRemoveAllWith(removeAll, removeForce, interactive, input)
}

func confirmRemoveAllWith(removeAll, removeForce *bool, interactive bool, input io.Reader) (bool, error) {
	if !*removeAll || *removeForce {
		return true, nil
	}
	if !interactive {
		log.Default.Error("stdin is not a terminal; use --force to confirm, or run in an interactive terminal")
		return false, exitWithCode(2)
	}
	fmt.Fprint(os.Stderr, "Proceed with the requested tracked targets? [y/N] ")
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
	if s.requestedRemoval == nil {
		s.requestedRemoval = collectRemovalTargets(s.state, removeAll, removeOnly, removeArgs, s.schemaOwner)
	}
	hadFailure := false

	switch {
	case *removeAll:
		// Iterate the collected targets, not the whole state: a schema-scoped
		// bulk removal must not reach past this project's ownership records.
		for toolName := range s.requestedRemoval {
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
	if err := state.RecordHostRoot(ls.State()); err != nil {
		log.Default.Warn("host registry not updated", "error", err)
	}
	return nil
}

func isInteractive() bool {
	fi, _ := os.Stdin.Stat()
	return fi != nil && fi.Mode()&os.ModeCharDevice != 0
}
