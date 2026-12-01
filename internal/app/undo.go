package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

func relativeTime(t time.Time) string {
	d := time.Since(t)
	if d < 0 {
		return "in the future"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	case d < 48*time.Hour:
		return "yesterday"
	case d < 7*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	case d < 30*24*time.Hour:
		weeks := int(d.Hours() / (24 * 7))
		if weeks == 1 {
			return "1 week ago"
		}
		return fmt.Sprintf("%d weeks ago", weeks)
	case d < 365*24*time.Hour:
		months := int(d.Hours() / (24 * 30))
		if months == 1 {
			return "1 month ago"
		}
		return fmt.Sprintf("%d months ago", months)
	default:
		years := int(d.Hours() / (24 * 365))
		if years == 1 {
			return "1 year ago"
		}
		return fmt.Sprintf("%d years ago", years)
	}
}

// flags maintained in help.go:printCommandHelp
// newUndoCmd builds `depengine undo`.
func newUndoCmd() *cobra.Command {
	undoList := new(bool)
	undoSpecific := new(string)
	undoJSON := new(bool)
	undoFormat := new(string)

	cmd := &cobra.Command{
		Use:     "undo",
		Aliases: []string{"rollback"},
		Short:   ifPT("Obsoleto: reverter para um snapshot anterior do estado", "Deprecated: revert to a previous state snapshot"),
		Long:    ifPT("Obsoleto: use o gerenciador responsável para reverter ferramentas individualmente após verificar o estado. Reverte para um snapshot anterior do estado. A remoção de ferramentas adicionadas depois do snapshot verifica o alvo registrado antes de agir; registros sem OwnerSchemaPath são recusados como em 'remove', e ferramentas apenas observadas externamente e observações drifted, unknown ou broken preservam o state e falham. Recusa mutações enquanto houver uma tentativa de instalação ou journal de preparação ou substituição pendente neste state root; --list permanece disponível.", "Deprecated: use the responsible package manager to revert tools individually after inspecting their state. Revert to a previous state snapshot. Removing tools added after the snapshot verifies the recorded target first; records without OwnerSchemaPath are refused as in 'remove', and externally observed tools and drifted, unknown or broken observations preserve state and fail. Refuses mutations while an install attempt or preparation or replacement journal is unresolved in this state root; --list remains available."),
		Example: `  depengine undo --list                # list available snapshots
  depengine undo --snapshot <path>     # restore one snapshot`,
		GroupID: groupManage,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(undoFormat, undoJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			if *undoFormat != "json" {
				fmt.Fprintln(os.Stderr, "warning: depengine undo is deprecated; inspect state and use the responsible package manager to revert tools individually")
			}
			return runUndo(cmd.Context(), undoList, undoSpecific, undoJSON)
		},
	}
	f := cmd.Flags()
	f.BoolVar(undoList, "list", false, "list available snapshots")
	f.StringVar(undoSpecific, "snapshot", "", "revert to specific snapshot file path")
	f.BoolVar(undoJSON, "json", false, "shorthand for --format=json")
	f.StringVar(undoFormat, "format", "text", "output format: text or json")
	return cmd
}

// runUndo reverts to a previous state snapshot. Thin orchestrator over the
// phase helpers below: list/target-selection → load → diff → remove →
// restore/report. Every exit code matches the pre-split behavior.
func runUndo(ctx context.Context, undoList *bool, undoSpecific *string, undoJSON *bool) error {
	if *undoList {
		return runUndoList(*undoJSON)
	}

	unlockMutations, err := holdHostMutations(ctx, false)
	if err != nil {
		return err
	}
	defer unlockMutations()

	snapPath, err := resolveUndoSnapshotPath(*undoSpecific)
	if err != nil {
		return err
	}

	snapState, err := state.LoadSnapshot(snapPath)
	if err != nil {
		log.Default.Error("load snapshot", "error", err)
		return exitWithCode(3)
	}

	ls, err := state.LoadLockedContext(ctx)
	if err != nil {
		log.Default.Error("state lock", "error", err)
		return exitWithCode(3)
	}
	defer func() { _ = ls.Close() }()

	curState := ls.State()
	if err := destructiveRecoveryError(curState); err != nil {
		log.Default.Error("pending recovery", "error", err)
		return exitWithCode(3)
	}
	added := diffUndoTools(curState.Tools, snapState.Tools)
	if len(added) == 0 {
		// Do not restore snapshot state here: tools the user deliberately
		// removed after the snapshot exist in snapState but not in curState;
		// restoring snapState.Tools would reintroduce phantom entries.
		log.Default.Info("nothing to undo (no tools were added since snapshot)")
		if *undoJSON {
			return writeUndoReport(snapPath, []string{}, []string{}, nil)
		}
		return nil
	}

	// The global v5 state does not track project claims. Never treat a
	// snapshot from a different schema (or an altered shared entry) as
	// authorization to remove packages from the current host.
	if err := validateUndoSnapshot(curState, snapState); err != nil {
		log.Default.Error("unsafe undo", "error", err)
		return exitWithCode(3)
	}

	// The last writer can match the snapshot while another schema added a
	// record in between. Release only records this snapshot's schema owns.
	// A first-install snapshot has no schema identity, so fall back to the
	// current last writer rather than treating every owner as removable.
	owner := snapState.SchemaPath
	if owner == "" {
		owner = curState.SchemaPath
	}
	toRemove, foreign := splitUndoOwnership(added, curState.Tools, owner)
	if len(foreign) > 0 {
		log.Default.Warn("undo preserves tools tracked by another schema", "schema", owner, "tools", strings.Join(foreign, ", "))
	}
	if len(toRemove) == 0 {
		if *undoJSON {
			return writeUndoReport(snapPath, []string{}, []string{}, foreign)
		}
		return nil
	}

	facts := gatherUndoFacts()
	clan := platform.ResolveFamily(facts)
	executor := exec.New()
	exec.WithRunner(run.OSExecRunner{})(executor)
	if facts != nil {
		exec.WithFacts(facts)(executor)
		exec.WithAdapters(exec.NewNativeAdapter(clan))(executor)
	}
	originalTools, succeeded, hadFailure := removeUndoTools(ctx, toRemove, curState, executor, clan)
	saveErr := finalizeUndo(ls, curState, snapState, toRemove, succeeded, hadFailure)
	requested := make(map[string]bool, len(toRemove))
	for _, name := range toRemove {
		requested[name] = true
	}
	recordRemoveJournal("undo", nil, succeeded, requested, originalTools)
	if *undoJSON && (saveErr == nil || hadFailure) {
		if err := writeUndoReport(snapPath, sortedBoolKeys(succeeded), missingStringKeys(toRemove, succeeded), foreign); err != nil {
			return exitWithCode(3)
		}
	}
	return saveErr
}

// undoMachineReport is the `undo --format json` payload for an executed undo.
type undoMachineReport struct {
	Snapshot  string   `json:"snapshot"`
	Removed   []string `json:"removed"`
	Failed    []string `json:"failed"`
	Preserved []string `json:"preserved,omitempty"`
}

func writeUndoReport(snapshot string, removed, failed, preserved []string) error {
	return writeMachineOutput(os.Stdout, "undo", undoMachineReport{Snapshot: snapshot, Removed: removed, Failed: failed, Preserved: preserved})
}

// missingStringKeys returns the sorted names present in want and absent from
// done, so a machine consumer can retry exactly the failed removals.
func missingStringKeys(want []string, done map[string]bool) []string {
	missing := make([]string, 0, len(want))
	for _, name := range want {
		if !done[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

// runUndoList prints available snapshots newest-first.
func runUndoList(jsonOut bool) error {
	snapshots, err := state.ListSnapshots()
	if err != nil {
		log.Default.Error("list snapshots", "error", err)
		return exitWithCode(3)
	}
	if jsonOut {
		return writeUndoListReport(snapshots)
	}
	if len(snapshots) == 0 {
		fmt.Fprintln(os.Stderr, "No snapshots available.")
		return nil
	}
	c := newCLIStyle(os.Stderr)
	_, _ = fmt.Fprintln(c.w, c.bold("Available snapshots:"))
	idxW := len(fmt.Sprintf("%d", len(snapshots)))
	for i, s := range snapshots {
		idx := i + 1
		// Column order answers the choosing question left to right: which
		// index do I pass, how old is it, what's inside. The full path is
		// noise in the common case — the filename alone identifies it.
		_, _ = fmt.Fprintf(c.w, "  %s  %s  %s  %s\n",
			c.cyan(padRight(fmt.Sprintf("%d", idx), idxW)),
			padRight(relativeTime(s.Timestamp), 14),
			c.dim(filepath.Base(s.Path)),
			c.dim(fmt.Sprintf("(%s)", plural(s.ToolCount, "tool"))))
	}
	return nil
}

// undoListMachineReport is the `undo --list --format json` payload. Snapshots
// keep the newest-first order the text view uses, so index N in the report is
// the index accepted by --snapshot.
type undoListMachineReport struct {
	Snapshots []undoSnapshotEntry `json:"snapshots"`
}

type undoSnapshotEntry struct {
	Index     int    `json:"index"`
	Path      string `json:"path"`
	Timestamp string `json:"timestamp"`
	Age       string `json:"age"`
	Tools     int    `json:"tools"`
}

func writeUndoListReport(snapshots []state.SnapshotInfo) error {
	report := undoListMachineReport{Snapshots: make([]undoSnapshotEntry, 0, len(snapshots))}
	for i, s := range snapshots {
		report.Snapshots = append(report.Snapshots, undoSnapshotEntry{
			Index:     i + 1,
			Path:      s.Path,
			Timestamp: s.Timestamp.UTC().Format(time.RFC3339),
			Age:       relativeTime(s.Timestamp),
			Tools:     s.ToolCount,
		})
	}
	return writeMachineOutput(os.Stdout, "undo", report)
}

// selectUndoSnapshotPath resolves a --snapshot spec against an already-listed
// snapshot set (newest-first). A numeric spec is a 1-based index; anything
// else passes through as a file path (backward compat). Pure: no I/O.
func selectUndoSnapshotPath(spec string, snapshots []state.SnapshotInfo) (string, error) {
	if n, err := strconv.Atoi(spec); err == nil {
		if n < 1 || n > len(snapshots) {
			log.Default.Error("invalid snapshot index", "index", n, "max", len(snapshots))
			return "", exitWithCode(2)
		}
		return snapshots[n-1].Path, nil
	}
	return spec, nil
}

// resolveUndoSnapshotPath maps the --snapshot flag to a snapshot file path:
// explicit spec (index or path), otherwise the newest snapshot. An empty set
// without a spec is exit 1; list failures are exit 3.
func resolveUndoSnapshotPath(undoSpecific string) (string, error) {
	if undoSpecific != "" {
		if _, err := strconv.Atoi(undoSpecific); err == nil {
			// Treat as index (1-based)
			snapshots, listErr := state.ListSnapshots()
			if listErr != nil {
				log.Default.Error("list snapshots", "error", listErr)
				return "", exitWithCode(3)
			}
			return selectUndoSnapshotPath(undoSpecific, snapshots)
		}
		// Treat as file path (backward compat)
		return undoSpecific, nil
	}
	snapshots, err := state.ListSnapshots()
	if err != nil {
		log.Default.Error("list snapshots", "error", err)
		return "", exitWithCode(3)
	}
	if len(snapshots) == 0 {
		log.Default.Error("no snapshot available for undo")
		return "", exitWithCode(1)
	}
	return snapshots[0].Path, nil
}

// diffUndoTools returns names of tools present in the current state but absent
// from the snapshot — the set undo must remove. Pure: no I/O.
func diffUndoTools(curTools, snapTools map[string]state.ToolState) []string {
	var toRemove []string
	for name := range curTools {
		if _, ok := snapTools[name]; !ok {
			toRemove = append(toRemove, name)
		}
	}
	return toRemove
}

// splitUndoOwnership separates additions since the snapshot that this undo may
// release from records another schema owns. SchemaPath records only the last
// writer, so the per-tool owner is the only evidence that an addition came from
// a different project. A record without an owner stays a removal candidate here
// and is refused later by the provenance gate, matching remove.
func splitUndoOwnership(added []string, curTools map[string]state.ToolState, snapshotSchema string) (removable, foreign []string) {
	owner := state.CanonicalSchemaPath(snapshotSchema)
	for _, name := range added {
		recorded := state.CanonicalSchemaPath(curTools[name].OwnerSchemaPath)
		if owner != "" && recorded != "" && recorded != owner {
			foreign = append(foreign, name)
			continue
		}
		removable = append(removable, name)
	}
	sort.Strings(removable)
	sort.Strings(foreign)
	return removable, foreign
}

// validateUndoSnapshot rejects detectable cross-schema and stale snapshots
// before any adapter probe or removal. SchemaPath is only the last writer,
// not per-tool ownership: passing this check does not establish exclusive
// ownership and is not a substitute for project claims.
func validateUndoSnapshot(current, snapshot *state.State) error {
	if current == nil || snapshot == nil {
		return fmt.Errorf("missing current or snapshot state")
	}
	if snapshot.SchemaPath != "" {
		if current.SchemaPath == "" || filepath.Clean(current.SchemaPath) != filepath.Clean(snapshot.SchemaPath) {
			return fmt.Errorf("snapshot schema %q differs from current state schema %q; undo requires project ownership evidence", snapshot.SchemaPath, current.SchemaPath)
		}
	} else if len(snapshot.Tools) > 0 && current.SchemaPath != "" {
		return fmt.Errorf("snapshot has no schema identity but current state references %q; undo cannot establish ownership", current.SchemaPath)
	}

	// Undo only removes additions. It cannot restore an earlier version or
	// identity of a shared entry, and must not replace its tracked metadata.
	shared := make([]string, 0, len(snapshot.Tools))
	for name := range snapshot.Tools {
		if _, present := current.Tools[name]; present {
			shared = append(shared, name)
		}
	}
	sort.Strings(shared)
	for _, name := range shared {
		if !reflect.DeepEqual(snapshot.Tools[name], current.Tools[name]) {
			return fmt.Errorf("tool %q changed since snapshot; undo cannot safely revert shared state", name)
		}
	}
	return nil
}

// resolveUndoMethodKind returns the adapter kind for a tracked tool,
// falling back to the legacy Method field for old state files. Pure.
func resolveUndoMethodKind(toolState state.ToolState) string {
	if toolState.MethodKind != "" {
		return toolState.MethodKind
	}
	return toolState.Method // fallback for old state files
}

// gatherUndoFacts reads OS facts for the executor-local native adapter. On
// failure, the default bootstrap adapter retains its existing PATH fallback.
func gatherUndoFacts() *platform.Facts {
	if facts, err := platform.GatherFacts(run.OSExecRunner{}); err == nil {
		return facts
	} else {
		log.Default.Warn("could not gather OS facts; falling back to PATH-probing for native manager detection", "error", err)
	}
	return nil
}

// removeUndoTools removes each tool via its installing adapter (mirroring
// remove.go's state-driven Remover shape). It returns a copy of the
// pre-removal tool map, the per-tool success set, and whether any removal
// failed. Callers merge state with mergeUndoTools.
func removeUndoTools(ctx context.Context, toRemove []string, curState *state.State, executor *exec.Executor, clan string) (map[string]state.ToolState, map[string]bool, bool) {
	// Capture original state before removal, so failed tools can be preserved.
	originalTools := make(map[string]state.ToolState, len(curState.Tools))
	for k, v := range curState.Tools {
		originalTools[k] = v
	}
	succeeded := make(map[string]bool)
	hadFailure := false
	for _, name := range toRemove {
		toolState := curState.Tools[name]
		if toolState.ObservedOnly {
			log.Default.Error("undo cannot remove externally observed tool: depengine never installed it", "tool", name)
			hadFailure = true
			continue
		}
		if blockers := sharedPackageTargetBlockers(curState.Tools, name); len(blockers) != 0 {
			log.Default.Error("undo cannot remove potentially shared package target", "tool", name, "other_tools", blockers)
			hadFailure = true
			continue
		}
		// Match remove: a tracked record without recorded provenance is not
		// evidence that depengine installed the target. Refuse instead of
		// releasing state or invoking an adapter on an unproven installation.
		if toolState.OwnerSchemaPath == "" {
			log.Default.Error("undo cannot remove tool without recorded installation provenance; inspect the responsible package manager and use 'depengine forget <tool>' only to drop tracking", "tool", name)
			hadFailure = true
			continue
		}
		if detail, err := crossStateRemovalConflict(name, toolState, clan); err != nil {
			log.Default.Error("undo cannot verify other state roots; repair access to the registry and registered state files or inspect the responsible package manager", "tool", name, "error", err)
			hadFailure = true
			continue
		} else if detail != "" {
			log.Default.Error(detail)
			hadFailure = true
			continue
		}

		log.Default.Info("removing tool added after snapshot", "tool", name, "method", toolState.Method)

		methodKind := resolveUndoMethodKind(toolState)
		if methodKind == "aur" {
			provider := strings.TrimSpace(toolState.Provider)
			if provider == "" {
				log.Default.Warn("AUR provider is unknown; undo cannot safely reconstruct the removal adapter", "tool", name)
				hadFailure = true
				continue
			}
			exec.WithAdapters(ecosystem.NewAURAdapter(provider))(executor)
		}

		adapter := executor.LookupAdapter(methodKind)
		if adapter == nil {
			log.Default.Warn("adapter not found — manual removal may be needed", "tool", name, "method", toolState.Method, "methodKind", methodKind)
			hadFailure = true
			continue
		}

		mc := &config.MethodCandidate{
			Kind:               methodKind,
			Config:             toolState.Config,
			OwnsArchivePayload: toolState.ArchivePayloadOwned(),
		}
		tool := &config.Tool{Name: name}
		resolved, verification, err := executor.ResolveAndVerifyCandidate(ctx, tool, mc, clan)
		if err != nil {
			log.Default.Error("verify removal target during undo", "tool", name, "error", err)
			hadFailure = true
			continue
		}
		if resolved == nil {
			log.Default.Error("verify removal target during undo", "tool", name, "error", "resolved plan is missing")
			hadFailure = true
			continue
		}
		switch verification.State {
		case plan.StateAbsent:
			log.Default.Info("tracked target already absent during undo", "tool", name)
			succeeded[name] = true
			continue
		case plan.StateSatisfied:
			if !adapter.CanRemove() {
				log.Default.Warn("adapter does not support automated removal — manual removal needed", "tool", name, "method", toolState.Method, "methodKind", methodKind)
				hadFailure = true
				continue
			}
		case plan.StateDrifted, plan.StateUnknown, plan.StateBroken:
			log.Default.Error("cannot safely remove target during undo with unverified identity or presence; if it changed outside depengine, run 'depengine forget <tool>' and clean up manually", "tool", name, "state", verification.State, "detail", verification.Detail)
			hadFailure = true
			continue
		default:
			log.Default.Error("cannot safely remove target during undo", "tool", name, "state", verification.State)
			hadFailure = true
			continue
		}

		removeCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := executor.RemoveResolvedCandidate(removeCtx, run.OSExecRunner{}, tool, mc, resolved); err != nil {
			log.Default.Error("remove failed during undo", "tool", name, "error", err)
			hadFailure = true
			cancel()
			continue
		}
		cancel()

		log.Default.Info("removed during undo", "tool", name)
		succeeded[name] = true
	}
	return originalTools, succeeded, hadFailure
}

// mergeUndoTools only releases additions actually removed by undo. Restoring
// the snapshot's whole Tools map would resurrect records for tools removed
// after the snapshot and overwrite newer observations of shared entries.
func mergeUndoTools(curState *state.State, toRemove []string, succeeded map[string]bool) {
	for _, name := range toRemove {
		if succeeded[name] {
			delete(curState.Tools, name)
		}
	}
}

// finalizeUndo merges removal results into state (resource release),
// persists, and reports. Exit 3 on save failure, exit 1 when any removal
// failed, nil on full success.
func finalizeUndo(ls *state.LockedState, curState, snapState *state.State, toRemove []string, succeeded map[string]bool, hadFailure bool) error {
	if hadFailure {
		log.Default.Error("undo: some removals failed — saving partial state")
	}

	// Undo uninstalls the tool, so its dependent claims must go with it. The
	// now-zero-ref resources stay recorded: undo has no authority to delete
	// host resources it did not verify as safe to remove.
	for _, name := range toRemove {
		if !succeeded[name] {
			continue
		}
		release, err := plan.ReleaseDependentResources(curState.OwnedResources, name)
		if err != nil {
			log.Default.Error("release owned resources after undo", "tool", name, "error", err)
			return exitWithCode(3)
		}
		curState.OwnedResources = release.Updated
	}
	mergeUndoTools(curState, toRemove, succeeded)
	curState.SchemaPath = snapState.SchemaPath
	curState.SchemaModifiedAt = snapState.SchemaModifiedAt

	if err := ls.Save(); err != nil {
		log.Default.Error("save state after undo", "error", err)
		return exitWithCode(3)
	}
	if err := state.RecordHostRoot(ls.State()); err != nil {
		log.Default.Warn("host registry not updated", "error", err)
	}

	if hadFailure {
		log.Default.Error("undo: some removals failed, manual cleanup may be needed")
		return exitWithCode(1)
	}

	log.Default.Info("undo complete", "tools_removed", len(toRemove))
	return nil
}
