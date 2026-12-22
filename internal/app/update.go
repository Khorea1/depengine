package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// newUpdateCmd builds `depengine update`.
func newUpdateCmd() *cobra.Command {
	updateSchema := new(string)
	updateManifest := new(string)
	updateNoManifest := new(bool)
	updateLock := new(string)
	updateProfile := new(string)
	updateFrozen := new(bool)
	updateDryRun := new(bool)
	updateVerbose := new(bool)
	updateQuiet := new(bool)
	updateJSON := new(bool)
	updatePrune := new(bool)
	updateRepin := new(bool)
	updateFormat := new(string)
	updateCatalog := new([]string)
	updateNoCatalog := new(bool)

	cmd := &cobra.Command{
		Use:     "update",
		Aliases: []string{"lock"},
		Short:   ifPT("Resolver referências e gravar o lock; métodos delegados não fixam versões", "Resolve references and write the lock; delegated methods do not pin versions"),
		Long: ifPT("Resolver referências e gravar o lock; métodos delegados não fixam versões.\n\nResolve candidatos nativos contra o índice de pacotes atual e não o sincroniza. Em um sistema cujo índice nunca foi sincronizado, um pacote que existe no repositório é relatado como ausente do índice atual, com a indicação de executar antes a atualização do gerenciador de pacotes; install sincroniza o índice antes de sondar.",
			"Resolve references and write the lock; delegated methods do not pin versions.\n\nResolves native candidates against the current package index and does not sync it. On a system whose index was never synced, a package that exists upstream is reported as missing from the current index with a hint to run the package manager's update first; install does sync the index before probing."),
		Example: `  depengine update                    # resolve mutable references; write depengine.lock
  depengine update --dry-run -v       # show the pins without writing
  depengine update --profile desktop  # refresh tagged tools (requires a v2 lock)
  depengine update --prune             # report metadata removed for deleted tools
  depengine update --repin             # accept declaration drift, keep every pin (no re-resolution)`,
		GroupID: groupManage,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(updateFormat, updateJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			*updateJSON = *updateFormat == "json"
			catalog, err := catalogFromCommand(cmd)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runUpdate(cmd.Context(), updateOptions{schema: updateSchema, manifest: updateManifest, noManifest: updateNoManifest, lock: updateLock, profile: updateProfile, frozen: updateFrozen, dryRun: updateDryRun, verbose: updateVerbose, quiet: updateQuiet, json: updateJSON, prune: updatePrune, repin: updateRepin, catalog: catalog})
		},
	}
	f := cmd.Flags()
	f.StringVar(updateSchema, "schema", defaultSchemaPath(), "path to schema.toml")
	f.StringVar(updateManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(updateNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	addCatalogFlags(cmd, updateCatalog, updateNoCatalog)
	addOptionalFlags(cmd)
	f.StringVar(updateLock, "lock", "", "path to depengine.lock (default: alongside schema.toml)")
	f.StringVar(updateProfile, "profile", "", ifPT("resolver ferramentas com tags correspondentes (lista separada por vírgulas); requer lock v2", "re-resolve tools with matching tags (comma-separated list); requires a v2 lock"))
	f.BoolVar(updateFrozen, "frozen-lockfile", false, "abort if depengine.lock does not exist")
	f.BoolVar(updateDryRun, "dry-run", false, "show what would be updated without writing lock")
	f.BoolVar(updatePrune, "prune", false, "report obsolete lock metadata removed for tools absent from the full effective schema")
	f.BoolVar(updateRepin, "repin", false, ifPT("re-vincular metadados de intenção à declaração atual mantendo todos os pins, sem re-resolver seletores mutáveis; requer lock v2", "rebind intent metadata to the current declaration keeping every pin, without re-resolving mutable selectors; requires a v2 lock"))
	f.BoolVarP(updateVerbose, "verbose", "v", false, "include the resolved lock projection in the output")
	f.BoolVar(updateQuiet, "quiet", false, "suppress progress and the Next hint")
	f.BoolVar(updateJSON, "json", false, "shorthand for --format=json")
	f.StringVar(updateFormat, "format", "text", "output format: text or json")
	return cmd
}

// updateOptions is the resolved flag surface for `depengine update`.
type updateOptions struct {
	schema     *string
	manifest   *string
	noManifest *bool
	lock       *string
	profile    *string
	frozen     *bool
	dryRun     *bool
	verbose    *bool
	quiet      *bool
	json       *bool
	prune      *bool
	repin      *bool
	catalog    *config.Catalog
}

func runUpdate(ctx context.Context, opts updateOptions) error {
	lg := log.Default
	quiet := *opts.quiet

	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}

	project, err := loadProject(*opts.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: manifestPath, ManifestAuto: manifestAuto, Provenance: true, Catalog: opts.catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("update", err, *opts.json)
	}
	if err := validateToolSelectors(project.Schema, "", "", *opts.profile); err != nil {
		return err
	}
	project.presentWarnings("")
	*opts.schema = project.SchemaPath
	s, clan, facts, manifestCount := project.Schema, project.Clan, project.Facts, project.ManifestCount
	if manifestAuto && manifestCount > 0 {
		fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", manifestPath, manifestCount)
	}
	if project.CatalogCount > 0 {
		fmt.Fprintf(os.Stderr, "  catalog: %s (%s)\n", strings.Join(project.CatalogRoots, string(os.PathListSeparator)), catalogCountText(project.CatalogCount))
	}

	// Keep requested metadata for the complete effective schema before filtering.
	fullSchema := *s
	// Coverage follows the executable target, not the declared closure: a
	// dependency_only tool behind an edge these facts disable never runs
	// and must not block the update (see config.ExecutableTools).
	fullInstallTools := config.ExecutableTools(filterTools(s.Tools, "", "", ""), facts)
	projectionCoverage := universalLockCoverageNames(fullInstallTools)
	methodsHash, sourceHash, err := lock.SnapshotIntentMetadata(&fullSchema)
	if err != nil {
		return exitWithCode(1)
	}
	recipeDigests, err := lock.SnapshotRecipeDigests(&fullSchema)
	if err != nil {
		return exitWithCode(1)
	}
	s.Tools = filterTools(s.Tools, "", "", *opts.profile)
	// Aligned KV block up front — same header language as install — so the
	// plan (what schema, which target, how many tools) reads in one glance
	// before the spinner takes over the line below.
	c := newCLIStyle(os.Stderr)
	if !quiet {
		printKV(c, "depengine update",
			[2]string{"schema", *opts.schema},
			[2]string{"target", fmt.Sprintf("%s (%s) · %s", facts.DistroID, clan, facts.TargetArch)},
			[2]string{"tools", fmt.Sprintf("%d", len(s.Tools))},
		)
	}

	lockPath := lock.Path(*opts.schema, *opts.lock)
	if *opts.lock == "" && !quiet && hasSelectedOptionalDependencies(fullSchema.Tools) {
		fmt.Fprintln(os.Stderr, "  optional dependencies: use a separate --lock path if this lockfile is shared by machines with different selections")
	}
	if *opts.frozen {
		if _, err := os.Stat(lockPath); err != nil { // #nosec G703 -- lockPath is derived from the validated schema path.
			lg.Error("frozen-lockfile: lockfile not found", "path", lockPath)
			return exitWithCode(2)
		}
	}
	// Keep a lock refresh from changing the desired target while a concurrent
	// install/upgrade is reconciling that target against the physical host.
	// All CLI writers acquire the host mutation guard before lockfile/state
	// transactions. Read-only previews do not need it.
	unlockMutations, err := holdHostMutations(ctx, *opts.dryRun)
	if err != nil {
		return err
	}
	defer unlockMutations()

	// Hold the per-file OS lock across Load -> resolution -> Save. Locking
	// only Save would still lose concurrent profile updates.
	if !*opts.dryRun {
		txn, err := lock.AcquireTransaction(ctx, lockPath)
		if err != nil {
			return fmt.Errorf("acquire update lock transaction: %w", err)
		}
		defer func() { _ = txn.Close() }()
	}
	oldLock, err := lock.Load(lockPath)
	if err != nil {
		lg.Warn("existing lock unreadable; pins not carried over", "path", lockPath, "error", err)
		oldLock = nil
	}
	// A partial refresh cannot promote a lock without a previous projection.
	// Refuse before resolving any candidates or writing the lock.
	if *opts.profile != "" && (oldLock == nil || oldLock.Version != lock.CurrentVersion) {
		lg.Error("profiled update requires a readable v2 lock", "hint", "run 'depengine update' without --profile")
		return exitWithCode(2)
	}
	if oldLock != nil && *opts.frozen {
		if drift := oldLock.ValidateAndroid(&fullSchema, facts); drift != nil {
			lg.Error("lock target changed", "error", drift)
			return exitWithCode(2)
		}
	}
	if opts.repin != nil && *opts.repin {
		var document plan.LockDocument
		if oldLock != nil && oldLock.Version == lock.CurrentVersion {
			var err error
			document, err = oldLock.ProjectionDocument()
			if err != nil {
				lg.Error("decode previous universal lock", "error", err)
				return exitWithCode(2)
			}
		}
		return runRepin(repinInput{
			opts: opts, lg: lg, lockPath: lockPath, fullSchema: fullSchema,
			fullInstallTools: fullInstallTools, clan: clan, facts: facts,
			projectionCoverage: projectionCoverage, methodsHash: methodsHash,
			sourceHash: sourceHash, digests: recipeDigests,
			previous: oldLock, previousDocument: document,
		})
	}
	done := func(string) {}
	if !quiet {
		done = spinner(ctx, "Resolving lockable selectors")
	}
	var previousDocument plan.LockDocument
	if oldLock != nil && oldLock.Version == lock.CurrentVersion {
		previousDocument, err = oldLock.ProjectionDocument()
		if err != nil {
			done("FAIL")
			lg.Error("decode previous universal lock", "error", err)
			return exitWithCode(2)
		}
	}
	if oldLock != nil && !*opts.frozen {
		if drift := oldLock.AndroidDrift(&fullSchema, facts); len(drift) != 0 {
			// A profile update refuses only a drifted pin it would retain.
			// Drifted tools the profile recalculates, and drifted tools with
			// no retained pin, refresh their snapshot with the update.
			var retained []string
			if *opts.profile != "" {
				for name := range drift {
					if _, selected := s.Tools[name]; selected {
						continue
					}
					if _, ok := previousDocument.EntryForTool(name); ok {
						retained = append(retained, name)
					}
				}
			}
			if len(retained) != 0 {
				sort.Strings(retained)
				done("FAIL")
				lg.Error("lock target changed", "error", drift[retained[0]])
				return exitWithCode(2)
			}
			names := make([]string, 0, len(drift))
			for name := range drift {
				names = append(names, name)
			}
			sort.Strings(names)
			lg.Warn("refreshing lock target", "detail", drift[names[0]])
		}
	}
	document, newLock, err := resolveUpdateDocument(updateLockInput{
		ctx:                ctx,
		opts:               opts,
		selected:           s,
		lg:                 lg,
		fullSchema:         fullSchema,
		fullInstallTools:   fullInstallTools,
		clan:               clan,
		facts:              facts,
		projectionCoverage: projectionCoverage,
		methodsHash:        methodsHash,
		sourceHash:         sourceHash,
		digests:            recipeDigests,
		previous:           oldLock,
		previousDocument:   previousDocument,
		done:               done,
	})
	if err != nil {
		return err
	}

	var prunedTools []string
	if *opts.prune {
		prunedTools = obsoleteLockToolNames(oldLock, previousDocument, fullSchema.Tools)
	}

	pinned := 0
	for _, entry := range document.Entries {
		if entry.Stability == plan.LockImmutable {
			pinned++
		}
	}

	if *opts.dryRun {
		done(c.cyan("dry-run"))
		c.arrow("would write %d pins to %s", pinned, lockPath)
		for _, entry := range document.Entries {
			fmt.Fprintf(os.Stderr, "  %s  → %s\n", entry.Tool.Name, c.cyan(updateProjectionValue(entry)))
		}
	} else {
		if err := lock.Save(lockPath, newLock); err != nil {
			done("FAIL")
			lg.Error("save lock", "error", err)
			return exitWithCode(1)
		}
		done(fmt.Sprintf("(%d pinned)", pinned))
	}
	if len(prunedTools) > 0 && !quiet {
		verb := "pruned"
		if *opts.dryRun {
			verb = "would prune"
		}
		fmt.Fprintf(os.Stderr, "  %s obsolete lock metadata for: %s\n", verb, strings.Join(prunedTools, ", "))
	}

	// Warn about installed tools whose versions no longer match the pins
	// that were just resolved. Warn-only: applying the new versions is a
	// separate install step.
	if !quiet {
		reportVersionDrift(ctx, document)
	}

	if *opts.verbose {
		for _, entry := range document.Entries {
			fmt.Fprintf(os.Stderr, "  %s  → %s\n", entry.Tool.Name, c.cyan(updateProjectionValue(entry)))
		}
	}

	if !*opts.dryRun {
		recordCommandJournal("update", state.JournalUpdated, s, "")
	}
	if hint := updateNextStepHint(*opts.dryRun); hint != "" {
		printNextStep(c, quiet, false, hint)
	}
	if *opts.json {
		report := buildUpdateMachineReport(lockPath, document, *opts.dryRun, prunedTools)
		if err := writeMachineOutput(os.Stdout, "update", report); err != nil {
			return exitWithCode(3)
		}
	}
	return nil
}

// updateLockInput carries the resolved update state needed to build a lock.
type updateLockInput struct {
	ctx                context.Context
	opts               updateOptions
	selected           *config.Schema
	lg                 *slog.Logger
	fullSchema         config.Schema
	fullInstallTools   map[string]*config.Tool
	clan               string
	facts              *platform.Facts
	projectionCoverage []string
	methodsHash        map[string]string
	sourceHash         map[string]string
	digests            map[string]string
	previous           *lock.Lock
	previousDocument   plan.LockDocument
	done               func(string)
}

func resolveUpdateDocument(in updateLockInput) (plan.LockDocument, *lock.Lock, error) {
	projectionSchema := in.fullSchema
	projectionSchema.Tools = make(map[string]*config.Tool, len(in.fullInstallTools))
	for name, tool := range in.fullInstallTools {
		_, selected := in.selected.Tools[name]
		if selected {
			projectionSchema.Tools[name] = tool
		}
	}
	input := universalLockInput{
		schema: &projectionSchema, clan: in.clan, facts: in.facts,
		schemaPath: *in.opts.schema, logger: in.lg,
		previous: in.previous, previousDocument: in.previousDocument,
		expectedTools: in.projectionCoverage, coverageTools: in.fullInstallTools,
	}
	if err := validateRetainedPins(in); err != nil {
		in.done("FAIL")
		in.lg.Error("retained lock coverage", "error", err)
		return plan.LockDocument{}, nil, exitWithCode(2)
	}
	document, err := resolveUniversalLockDocument(in.ctx, input)
	if err != nil {
		in.done("FAIL")
		in.lg.Error("resolve universal lock", "error", err)
		return plan.LockDocument{}, nil, exitWithCode(2)
	}
	newLock, err := lock.NewUniversal(document, in.methodsHash, in.sourceHash)
	if err == nil {
		newLock.AndroidFacts = lock.SnapshotAndroid(&in.fullSchema, in.facts)
		err = newLock.SetRecipeDigests(in.digests)
	}
	if err == nil {
		newLock.RetentionHash, err = snapshotRetention(in, document)
	}
	if err != nil {
		in.done("FAIL")
		in.lg.Error(
			"build universal lock", "error", err, "hint",
			"depengine update needs a concrete identity or a delegated install method for every selected tool; no partial v2 lock was written",
		)
		return plan.LockDocument{}, nil, exitWithCode(2)
	}
	return document, newLock, nil
}

// obsoleteLockToolNames reports metadata removed by normal v2 regeneration.
// Compare the previous lock against the full effective schema, not the profile.
// Neither the previous lock nor the freshly generated projection is mutated.
func obsoleteLockToolNames(previous *lock.Lock, document plan.LockDocument, fullTools map[string]*config.Tool) []string {
	if previous == nil {
		return nil
	}
	removed := make(map[string]struct{})
	record := func(name string) {
		if name == "" {
			return
		}
		if _, exists := fullTools[name]; !exists {
			removed[name] = struct{}{}
		}
	}
	for key := range previous.Tools {
		record(lockCandidateToolName(key))
	}
	for key := range previous.SourceHash {
		record(lockCandidateToolName(key))
	}
	for name := range previous.MethodsHash {
		record(name)
	}
	for name := range previous.RecipeDigest {
		record(name)
	}
	for _, entry := range document.Entries {
		record(entry.Tool.Name)
	}
	if len(removed) == 0 {
		return nil
	}
	names := make([]string, 0, len(removed))
	for name := range removed {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// updateMachineReport is the `update --format json` payload: every pin the
// resolved lock now carries, in stable tool order.
type updateMachineReport struct {
	LockPath       string             `json:"lock_path"`
	LockVersion    int                `json:"lock_version"`
	DryRun         bool               `json:"dry_run"`
	Pinned         int                `json:"pinned"`
	Tools          []updateMachinePin `json:"tools"`
	NativeFallback []string           `json:"native_fallback,omitempty"`
	PrunedTools    []string           `json:"pruned_tools,omitempty"`
	Repin          bool               `json:"repin,omitempty"`
	RepinnedTools  []repinChange      `json:"repinned_tools,omitempty"`
}

type updateMachinePin struct {
	Tool string `json:"tool"`
	Pin  string `json:"pin"`
}

// buildUpdateMachineReport reports the authoritative v2 projection.
func buildUpdateMachineReport(lockPath string, document plan.LockDocument, dryRun bool, prunedTools []string) updateMachineReport {
	report := updateMachineReport{
		LockPath:    lockPath,
		LockVersion: lock.CurrentVersion,
		DryRun:      dryRun,
		Tools:       []updateMachinePin{},
		PrunedTools: prunedTools,
	}
	for _, entry := range document.Entries {
		report.Tools = append(report.Tools, updateMachinePin{Tool: entry.Tool.Name, Pin: updateProjectionValue(entry)})
		if entry.Stability == plan.LockImmutable {
			report.Pinned++
		}
	}
	return report
}

// updateNextStepHint returns the command that applies a freshly written lock.
func updateNextStepHint(dryRun bool) string {
	if dryRun {
		return ""
	}
	return "run 'depengine install --frozen-lockfile' to apply the lock; delegated entries do not pin versions"
}

func updateProjectionValue(entry plan.LockProjection) string {
	identity := entry.Identity
	if entry.Stability == plan.LockDelegated {
		if identity.Package != "" {
			return identity.Package + " (delegated; version unpinned)"
		}
		return "delegated; version unpinned"
	}
	if identity.Digest != "" {
		return identity.Digest
	}
	if identity.Revision != "" {
		return identity.Revision
	}
	if identity.Version != "" {
		return identity.Version
	}
	if identity.Package != "" {
		return identity.Package
	}
	return "locked"
}

// reportVersionDrift compares freshly-resolved lock pins against the versions
// recorded in state and warns about installed tools that are now out of date.
// Warn-only by design: `depengine update` refreshes the lock; applying the new
// versions is a separate install step.
func reportVersionDrift(ctx context.Context, document plan.LockDocument) {
	ls, err := state.LoadSharedContext(ctx)
	if err != nil {
		return
	}
	defer func() { _ = ls.Close() }()
	st := ls.State()
	if len(st.Tools) == 0 {
		return
	}

	var drifted []string
	for name, ts := range st.Tools {
		if ts.Version == "" {
			continue
		}
		version := ""
		if entry, ok := document.EntryForTool(name); ok && entry.Stability == plan.LockImmutable {
			version = entry.Identity.Version
		}
		if version != "" && state.VersionOutdated(ts.Version, version) {
			drifted = append(drifted, fmt.Sprintf("%s: installed %s, pinned %s", name, ts.Version, version))
		}
	}
	if len(drifted) == 0 {
		return
	}
	sort.Strings(drifted)
	c := newCLIStyle(os.Stderr)
	_, _ = fmt.Fprintln(c.w, c.yellow("  ⚠ version drift: installed versions differ from newly-pinned versions"))
	for _, d := range drifted {
		_, _ = fmt.Fprintf(c.w, "    %s\n", d)
	}
	_, _ = fmt.Fprintln(c.w, c.dim("    Run 'depengine upgrade' to apply."))
}

// isTerminal reports whether the given file is connected to a terminal.
func isTerminal(f *os.File) bool {
	fi, _ := f.Stat()
	return fi != nil && fi.Mode()&os.ModeCharDevice != 0
}

// spinner runs a simple terminal spinner. It returns a done function that
// the caller must call with the final status text (e.g. "done (42 pinned)").
// When stderr is not a terminal, no spinner is shown and done simply prints
// the message + status.
func spinner(ctx context.Context, msg string) func(status string) {
	if !isTerminal(os.Stderr) {
		fmt.Fprint(os.Stderr, msg+" ")
		return func(status string) {
			fmt.Fprintf(os.Stderr, "%s\n", status)
		}
	}
	chars := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	stop := make(chan struct{})
	go func() {
		i := 0
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			default:
				fmt.Fprintf(os.Stderr, "\r%s %s ", msg, chars[i%len(chars)])
				i++
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	return func(status string) {
		close(stop)
		fmt.Fprintf(os.Stderr, "\r%s %s\n", msg, status)
	}
}
