package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/bundle"
	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/container"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/git"
	"github.com/Khorea1/depengine/internal/httpdownload"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// newInstallCmd builds `depengine install`. All flags are declared here,
// once — Cobra's --help, error messages, and shell completion are derived
// straight from this declaration.
func newInstallCmd() *cobra.Command {
	installSchema := new(string)
	installManifest := new(string)
	installNoManifest := new(bool)
	installDryRun := new(bool)
	installVerbose := new(bool)
	installJSON := new(bool)
	installFormat := new(string)
	installOnly := new(string)
	installSkip := new(string)
	installProfile := new(string)
	installFrozen := new(bool)
	installBundle := new(string)
	installLock := new(string)
	installDiagnose := new(bool)
	installLogLevel := new(string)
	installSortBy := new(string)
	installJobs := new(int)
	installAllowArbitrary := new(bool)
	installQuiet := new(bool)
	installCatalog := new([]string)
	installNoCatalog := new(bool)

	flags := installFlagRefs{
		schema:         installSchema,
		manifest:       installManifest,
		noManifest:     installNoManifest,
		dryRun:         installDryRun,
		verbose:        installVerbose,
		json:           installJSON,
		only:           installOnly,
		skip:           installSkip,
		profile:        installProfile,
		frozen:         installFrozen,
		bundle:         installBundle,
		diagnose:       installDiagnose,
		logLevel:       installLogLevel,
		sortBy:         installSortBy,
		jobs:           installJobs,
		allowArbitrary: installAllowArbitrary,
		quiet:          installQuiet,
	}

	cmd := &cobra.Command{
		Use:     "install",
		Aliases: []string{"i"},
		Short:   ifPT("Instalar ferramentas do schema.toml", "Install tools from schema.toml"),
		Example: `  depengine install                          # install every tool declared in schema.toml
  depengine install --only nvim              # one tool plus its dependencies
  depengine install --dry-run --sort-by name # preview the plan without mutating
  depengine install --frozen-lockfile        # reproducible install from depengine.lock
  depengine install --allow-arbitrary-code   # run pre_install/post_install hooks`,
		GroupID: groupManage,
		Args:    cobra.NoArgs,
		RunE: func(installCmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(installFormat, installJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			p, lg := collectInstallPlan(installCmd, flags)
			return runInstall(installCmd, p, lg)
		},
	}
	f := cmd.Flags()
	f.StringVar(installSchema, "schema", defaultSchemaPath(), "path to schema.toml")
	f.StringVar(installManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(installNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	addCatalogFlags(cmd, installCatalog, installNoCatalog)
	addOptionalFlags(cmd)
	f.BoolVar(installDryRun, "dry-run", false, "show what would be installed")
	f.BoolVar(installVerbose, "verbose", false, "deprecated compatibility flag; detailed output is already the default")
	f.BoolVar(installJSON, "json", false, "shorthand for --format=json")
	f.StringVar(installFormat, "format", "text", "output format: text or json")
	f.String("resume-replacement", "", "resume only TOOL after verifying processes stopped and replacement effects are safe to retry")
	f.StringVar(installOnly, "only", "", "only install specific tool")
	f.StringVar(installSkip, "skip", "", "skip specific tools (comma-separated)")
	f.StringVar(installProfile, "profile", "", "only install tools with any matching tag; comma-separated tags are unioned (e.g. minimal,desktop)")
	f.BoolVar(installFrozen, "frozen-lockfile", false, "fail if depengine.lock is missing, detectably stale, or lacks a supported required pin")
	f.StringVar(installBundle, "bundle", "", "install locked artifacts from a local frozen artifact bundle")
	f.StringVar(installLock, "lock", "", "lockfile to read (default: derived from schema path)")
	f.BoolVar(installDiagnose, "diagnose", false, "diagnostic mode: DEBUG + dry-run + detailed report")
	f.StringVar(installLogLevel, "log-level", "", "log level: debug, info, warn, error")
	f.StringVar(installSortBy, "sort-by", "", "sort output by: name, status, method")
	f.IntVar(installJobs, "jobs", 1, "max concurrent installations (default 1 = sequential)")
	f.BoolVar(installAllowArbitrary, "allow-arbitrary-code", false, "permit hooks, build scripts, and other arbitrary code execution")
	f.BoolVar(installAllowArbitrary, "yolo", false, "alias for --allow-arbitrary-code")
	if err := f.MarkHidden("yolo"); err != nil {
		panic(err)
	}
	f.BoolVar(installQuiet, "quiet", false, "suppress live per-tool status lines; show final per-tool report")
	return cmd
}

// installFlagRefs groups the Cobra flag bindings consumed by install setup.
// Keeping them in one value avoids an eighteen-argument setup call.
type installFlagRefs struct {
	schema         *string
	manifest       *string
	noManifest     *bool
	dryRun         *bool
	verbose        *bool
	json           *bool
	only           *string
	skip           *string
	profile        *string
	frozen         *bool
	bundle         *string
	diagnose       *bool
	logLevel       *string
	sortBy         *string
	jobs           *int
	allowArbitrary *bool
	quiet          *bool
}

// installPlan is the resolved, value-copied view of the install flags.
// collectInstallPlan applies --diagnose defaults (mutating only flags the
// user didn't explicitly set), picks the logger, validates --sort-by, and
// resolves the manifest path. Everything downstream reads this struct.
type installPlan struct {
	schema       string
	manifestFlag string
	manifestPath string
	manifestAuto bool
	noManifest   bool
	dryRun       bool
	verbose      bool
	json         bool
	only         string
	skip         string
	profile      string
	frozen       bool
	diagnose     bool
	logLevel     string
	sortBy       string
	jobs         int
	allowCode    bool
	quiet        bool
	lockDocument *plan.LockDocument
	lockPath     string
	bundle       string
	// facts are the detected host facts, set once the project is loaded. They
	// let frozen validation agree with resolution about which tools apply.
	facts *platform.Facts
}

// collectInstallPlan resolves flags into an installPlan plus the logger.
// Returns an ExitError(2) when --sort-by is invalid.
func collectInstallPlan(cmd *cobra.Command, flags installFlagRefs) (installPlan, *slog.Logger) {
	lg := log.Default
	p := installPlan{
		schema:       *flags.schema,
		manifestFlag: *flags.manifest,
		noManifest:   *flags.noManifest,
		dryRun:       *flags.dryRun,
		verbose:      *flags.verbose,
		json:         *flags.json,
		only:         *flags.only,
		skip:         *flags.skip,
		profile:      *flags.profile,
		frozen:       *flags.frozen,
		diagnose:     *flags.diagnose,
		logLevel:     *flags.logLevel,
		sortBy:       *flags.sortBy,
		jobs:         *flags.jobs,
		allowCode:    *flags.allowArbitrary,
		quiet:        *flags.quiet,
		bundle:       *flags.bundle,
	}

	if p.diagnose {
		// Only override flags the user didn't explicitly set.
		saw := make(map[string]bool)
		cmd.Flags().Visit(func(f *pflag.Flag) {
			saw[f.Name] = true
		})
		if !saw["dry-run"] {
			p.dryRun = true
			*flags.dryRun = true
		}
		if !saw["verbose"] {
			p.verbose = true
			*flags.verbose = true
		}
		if !saw["log-level"] {
			lg = log.New(os.Stderr, slog.LevelDebug)
		}
	}
	if p.logLevel != "" {
		lg = log.New(os.Stderr, log.LevelFromString(p.logLevel))
	}

	p.manifestPath, p.manifestAuto = resolveInstallManifestPath(p.noManifest, p.manifestFlag, config.DefaultManifestPath())
	return p, lg
}

// resolveInstallManifestPath maps --no-manifest/--manifest plus the
// auto-detected default into the effective manifest path. Pure: the default
// is passed in so tests don't touch XDG env.
func resolveInstallManifestPath(noManifest bool, flag, def string) (string, bool) {
	if noManifest || flag != "" {
		return flag, false
	}
	if def != "" {
		return def, true
	}
	return "", false
}

// validateInstallSortBy rejects unknown --sort-by values with ExitError(2).
func validateInstallSortBy(sortBy string, lg *slog.Logger) error {
	if sortBy == "" {
		return nil
	}
	if _, ok := exec.ParseSortField(sortBy); !ok {
		lg.Error("invalid --sort-by value", "value", sortBy, "valid", "name, status, method")
		return exitWithCode(2)
	}
	return nil
}

// printInstallHeader prints the aligned pre-run block answering "what
// schema, what target, how many tools, is this a dry run".
func printInstallHeader(cs *cliStyle, p installPlan, s *config.Schema, clan string, facts *platform.Facts, manifestCount int) {
	title := "depengine install"
	if p.dryRun {
		title = "depengine install — dry run (planning only)"
	}
	pairs := [][2]string{
		{"schema", p.schema},
	}
	if p.manifestAuto && manifestCount > 0 {
		pairs = append(pairs, [2]string{"manifest", fmt.Sprintf("%s (%s)", p.manifestPath, plural(manifestCount, "tool")+" merged")})
	}
	pairs = append(pairs,
		[2]string{"target", fmt.Sprintf("%s (%s) · %s", facts.DistroID, clan, facts.TargetArch)},
		[2]string{"tools", fmt.Sprintf("%d", len(s.Tools))},
	)
	printKV(cs, title, pairs...)
}

// newInstallExecutor wires the executor: adapters, schema info, logger,
// runner, facts, and the install plan's behavior options.
func newInstallExecutor(p installPlan, s *config.Schema, clan string, facts *platform.Facts, schemaModTime time.Time, lg *slog.Logger) *exec.Executor {
	ex := exec.New()
	exec.WithDefaultMethodOrder(s.Defaults.MethodOrder)(ex)
	adapters := []exec.AdapterV2{
		git.NewGitAdapter(),
		httpdownload.NewHTTPAdapter(),
		container.NewContainerAdapter(),
		exec.NewNativeAdapter(clan),
	}
	if helper := s.Defaults.AurHelper; helper != "" {
		adapters = append(adapters, ecosystem.NewAURAdapter(helper))
	}
	exec.WithAdapters(adapters...)(ex)
	exec.WithSchemaInfo(p.schema, schemaModTime)(ex)
	exec.WithLogger(lg)(ex)
	exec.WithRunner(run.NewLoggingRunner(run.OSExecRunner{}, lg))(ex)

	exec.WithFacts(facts)(ex)
	if p.dryRun {
		exec.WithDryRun()(ex)
	}
	if p.sortBy != "" {
		exec.WithSortBy(exec.SortField(p.sortBy))(ex)
	}
	if p.jobs > 1 {
		exec.WithMaxJobs(p.jobs)(ex)
	}
	if p.allowCode {
		exec.WithAllowArbitraryCode()(ex)
	}
	if p.quiet {
		exec.WithQuiet()(ex)
	}
	if p.diagnose {
		exec.WithDiagnose()(ex)
	}
	return ex
}

// resolveInstallLock only reads project locks. A missing lock permits policy
// execution; update is the sole writer and promotion point to v2.
func resolveInstallLock(p installPlan, s *config.Schema, lg *slog.Logger) (*lock.Lock, error) {
	lk, err := loadLockfile(p.schema, s, p.frozen, p.facts, lg, p.lockPath)
	if err != nil {
		return nil, err
	}
	if p.bundle != "" && (!p.frozen || lk == nil || lk.Version != lock.CurrentVersion) {
		return nil, fmt.Errorf("--bundle requires a current v2 frozen lockfile")
	}
	if !p.frozen {
		if err := validateInstallPackageLockIdentity(s, lk); err != nil {
			lg.Error("lockfile identity changed; refusing unpinned install", "error", err)
			return nil, exitWithCode(2)
		}
	}
	return lk, nil
}

// validateInstallBundle opens the exported directory, verifies every payload
// and returns the payload paths keyed by the locked artifact identity that the
// HTTP adapter will request during execution.
func validateInstallBundle(root string, document plan.LockDocument) (map[string]string, error) {
	expected, err := bundle.ArtifactEntries(document)
	if err != nil {
		return nil, err
	}
	entries, err := bundle.Open(root)
	if err != nil {
		return nil, err
	}
	if len(entries) != len(expected) {
		return nil, fmt.Errorf("bundle entries do not exactly match the selected frozen lock projection")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve bundle path: %w", err)
	}
	payloads := make(map[string]string, len(entries))
	available := make(map[string]bundle.Entry, len(entries))
	for _, entry := range entries {
		key := httpdownload.BundleArtifactKey(entry.Tool, entry.Method, entry.URL, entry.Checksum)
		available[key] = entry
	}
	for _, want := range expected {
		key := httpdownload.BundleArtifactKey(want.Tool, want.Method, want.URL, want.Checksum)
		got, ok := available[key]
		if !ok {
			return nil, fmt.Errorf("bundle is missing or mismatches locked artifact %s/%s", want.Tool, want.Method)
		}
		payloadPath := filepath.Join(absoluteRoot, filepath.FromSlash(got.Payload))
		payloads[key] = payloadPath
		if want.Method == "android" || want.Method == "appimage" {
			payloads[httpdownload.BundleArtifactKey(want.Tool, "http", want.URL, want.Checksum)] = payloadPath
		}
	}
	return payloads, nil
}

// installOutputMode selects the report rendering path. Pure.
func installOutputMode(json, quiet, verbose bool) string {
	if json {
		return "json"
	}
	if quiet || verbose {
		return "detail"
	}
	return "summary"
}

// renderInstallReport prints the execution report: JSON, the detail table
// (--quiet needs it as the only detail surface, --verbose asks for the
// recap), or the one-line summary. Plain and dry-run installs skip the
// table — the live ✓/✗/→ lines already told the story.
func renderInstallReport(report *exec.ExecReport, p installPlan, cs *cliStyle) {
	switch installOutputMode(p.json, p.quiet, p.verbose) {
	case "json":
		_ = writeMachineOutput(os.Stdout, "install", json.RawMessage(report.JSON()))
	case "detail":
		fmt.Fprint(os.Stderr, report.Detail())
	default:
		fmt.Fprintln(os.Stderr, report.Summary())
	}

	if p.dryRun && !p.json {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, cs.cyan("Dry run — read-only resolution/checks may run; mutation steps were not executed. Remove --dry-run to install."))
		fmt.Fprintln(os.Stderr, "The preview does not guarantee execution; unresolved install attempts are checked only during a real install.")
	}
}

// shouldShareInstallHint is true after a successful real install. Pure.
func shouldShareInstallHint(report *exec.ExecReport, dryRun bool) bool {
	return report.Failed == 0 && report.Success > 0 && !dryRun
}

// installNextStepHint returns the one follow-up that moves a successful
// install toward a reproducible lock. A missing or legacy lock is never
// extended by install, so update is the next step.
// Pure.
func installNextStepHint(p installPlan, lk *lock.Lock, report *exec.ExecReport) string {
	if !shouldShareInstallHint(report, p.dryRun) {
		return ""
	}
	if lk != nil && lk.Version == lock.CurrentVersion {
		return ""
	}
	return "run 'depengine update' to pin exact identities in depengine.lock"
}

// installExitForReport maps a finished report to the process exit. Pure.
func installExitForReport(report *exec.ExecReport) error {
	if report.Failed > 0 {
		return exitWithCode(1)
	}
	return nil
}

// finishInstallRun synchronizes
// recorded versions, prints the share hint, and maps the report to an exit.
// Install never rewrites the project lock; its identity is owned by update.
func finishInstallRun(ctx context.Context, report *exec.ExecReport, p installPlan, s *config.Schema, lockPath string, lk *lock.Lock, lg *slog.Logger, cs *cliStyle) error {
	if !p.dryRun {
		// Reconcile recorded versions with the lock: backfill versions the
		// adapter could not determine (e.g. {latest} pins baked into URLs)
		// and surface installed-vs-pinned mismatches instead of a silent
		// "already installed".
		syncInstalledVersions(ctx, s, lockPath, report, lg)
	}

	// After successful install, guide the user to share.
	if shouldShareInstallHint(report, p.dryRun) {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, cs.dim("Share schema.toml in git so others can reproduce your declared tool set:"))
		if lk != nil {
			fmt.Fprintln(os.Stderr, cs.dim("  git add schema.toml depengine.lock && git commit"))
		} else {
			fmt.Fprintln(os.Stderr, cs.dim("  git add schema.toml && git commit"))
		}
	}

	if hint := installNextStepHint(p, lk, report); hint != "" {
		printNextStep(cs, p.quiet, p.json, hint)
	}

	return installExitForReport(report)
}

func shouldWarnDeprecatedVerbose(cmd *cobra.Command) bool {
	return cmd.Flags().Changed("verbose")
}

// runInstall installs tools from schema.toml. Thin orchestrator over the
// phase helpers above — flag resolution, header, executor build, lock,
// execute, render, finish.
func runInstall(cmd *cobra.Command, p installPlan, lg *slog.Logger) error {
	resume, _ := cmd.Flags().GetString("resume-replacement")
	if cmd.Flags().Changed("resume-replacement") {
		if strings.TrimSpace(resume) == "" || strings.Contains(resume, ",") || p.dryRun || p.diagnose || p.only != "" || p.skip != "" || p.profile != "" {
			lg.Error("--resume-replacement requires one tool and cannot be combined with selectors, dry-run or diagnose")
			return exitWithCode(2)
		}
		p.only = resume
	}
	selectedLock, _ := cmd.Flags().GetString("lock")
	p.lockPath = selectedLock
	if p.bundle != "" && !p.frozen {
		return fmt.Errorf("--bundle requires --frozen-lockfile")
	}

	ctx := cmd.Context()

	if err := validateInstallSortBy(p.sortBy, lg); err != nil {
		return err
	}

	catalog, err := catalogFromCommand(cmd)
	if err != nil {
		lg.Error("resolve catalog", "error", err)
		return exitWithCode(2)
	}

	project, err := loadProject(p.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: p.manifestPath, Provenance: true, Catalog: catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("install", err, p.json)
	}
	project.presentWarnings("")
	p.schema = project.SchemaPath
	s, clan, facts, manifestCount := project.Schema, project.Clan, project.Facts, project.ManifestCount
	p.facts = facts

	// Reject selectors before any run header or execution: a typo used to
	// fall through to an empty plan and exit 0.
	if err := validateToolSelectors(s, p.only, p.skip, p.profile); err != nil {
		return err
	}

	if shouldWarnDeprecatedVerbose(cmd) {
		fmt.Fprintln(os.Stderr, "depengine: --verbose is deprecated; detailed output is already the default. Use --quiet to suppress live per-tool status lines.")
	}

	// One aligned block instead of several scattered Fprintf calls — a
	// single glance answers "what schema, what target, how many tools,
	// is this a dry run" before any per-tool output starts scrolling by.
	cs := newCLIStyle(os.Stderr)
	printInstallHeader(cs, p, s, clan, facts, manifestCount)
	if project.CatalogCount > 0 {
		fmt.Fprintf(os.Stderr, "  catalog: %s (%s)\n", strings.Join(project.CatalogRoots, string(os.PathListSeparator)), catalogCountText(project.CatalogCount))
	}

	schemaFile, err := os.Stat(p.schema)
	if err != nil {
		lg.Error("stat schema", "error", err)
		return exitWithCode(exitCodeForError(err))
	}

	// Lock semantics follow the effective install closure. A partial lock
	// produced for a profile/--only selection must not be rejected because an
	// intentionally omitted tool lacks pins, while dependencies pulled into the
	// closure remain validated.
	s.Tools = filterTools(s.Tools, p.only, p.skip, p.profile)
	ex := newInstallExecutor(p, s, clan, facts, schemaFile.ModTime(), lg)

	lockPath := lock.Path(p.schema, p.lockPath)
	unlockMutations, err := holdHostMutations(ctx, p.dryRun)
	if err != nil {
		return err
	}
	defer unlockMutations()

	// Keep the selected lock snapshot stable against concurrent update until
	// execution and version reconciliation finish. Install never writes it.
	if !p.dryRun {
		txn, err := lock.AcquireTransaction(ctx, lockPath)
		if err != nil {
			return fmt.Errorf("acquire install lock transaction: %w", err)
		}
		defer func() { _ = txn.Close() }()
	}
	ctx, lk, err := applyInstallLock(ctx, &p, s, ex, lg)
	if err != nil {
		return err
	}

	if resume != "" && p.lockDocument == nil {
		lg.Error("--resume-replacement requires the matching v2 lockfile")
		return exitWithCode(3)
	}
	if !p.dryRun && resume == "" {
		if _, err := state.SaveSnapshotContext(ctx); err != nil {
			lg.Warn("could not save pre-install snapshot", "error", err)
		}
	}

	if p.diagnose {
		lg.Debug("facts", "facts", facts)
		lg.Debug("schema", "tools", len(s.Tools))
	}

	var report *exec.ExecReport
	if resume != "" {
		report, err = ex.ResumeReplacement(ctx, s, clan, resume)
	} else {
		report, err = ex.Execute(ctx, s, clan)
	}
	if err != nil {
		if report != nil {
			renderInstallReport(report, p, cs)
			if !p.dryRun {
				recordInstallJournal(report, s)
			}
		}
		lg.Error("execute failed", "error", err)
		return exitWithCode(exitCodeForError(err))
	}

	renderInstallReport(report, p, cs)
	if !p.dryRun {
		recordInstallJournal(report, s)
	}

	if resume != "" {
		return installExitForReport(report)
	}
	return finishInstallRun(ctx, report, p, s, lockPath, lk, lg, cs)
}

// applyInstallLock resolves the install lock and applies its pinning and
// offline-bundle context. The caller keeps the transaction guard open for the
// duration of execution.
func applyInstallLock(ctx context.Context, p *installPlan, s *config.Schema, ex *exec.Executor, lg *slog.Logger) (context.Context, *lock.Lock, error) {
	lk, err := resolveInstallLock(*p, s, lg)
	if err != nil {
		return ctx, nil, err
	}
	if !p.frozen && lk != nil && lk.Version == 1 {
		exec.WithCandidatePinning(newLegacyCandidateApplier(lk))(ex)
	}
	if !p.frozen && (lk == nil || lk.Version == 1) {
		// Policy execution is not authorization to replace a drifted target.
		exec.WithNoImplicitReplacement()(ex)
		if lk == nil {
			lg.Warn("no lockfile; installing current policy without reproducible pins; run 'depengine update' to create a lock")
		} else {
			lg.Warn("legacy lock is read-only; run 'depengine update' to migrate to v2")
		}
	}
	if lk != nil && lk.Version == lock.CurrentVersion {
		document, err := lk.ProjectionDocument()
		if err != nil {
			return ctx, nil, fmt.Errorf("load universal lock projection: %w", err)
		}
		p.lockDocument = &document
		exec.WithLockDocument(document)(ex)
		if p.bundle != "" {
			payloads, err := validateInstallBundle(p.bundle, document)
			if err != nil {
				return ctx, nil, fmt.Errorf("validate offline bundle: %w", err)
			}
			for _, entry := range document.Entries {
				hasDownload := false
				for _, artifact := range entry.Identity.Artifacts {
					if artifact.URL != "" {
						hasDownload = true
						break
					}
				}
				if !hasDownload {
					continue
				}
				switch entry.Candidate.Method {
				case "http", "android", "appimage", "github":
				default:
					return ctx, nil, fmt.Errorf("--bundle cannot safely execute download method %q for tool %q", entry.Candidate.Method, entry.Tool.Name)
				}
			}
			if len(payloads) == 0 {
				return ctx, nil, fmt.Errorf("--bundle has no locked downloadable artifacts")
			}
			ctx = httpdownload.WithBundlePayloads(ctx, payloads)
		}
	}
	return ctx, lk, nil
}

// syncInstalledVersions reconciles recorded versions with lock pins after an
// install run. Two jobs:
//  1. Tools that were installed this run but whose adapter could not
//     determine a version (e.g. a {latest} pin baked into the download URL)
//     get the pinned version recorded, so status/sbom never report 0.0.0
//     when the pin is knowable.
//  2. Already-installed tools whose recorded version differs from the
//     current pin get a visible mismatch warning instead of a silent
//     "already installed".
func syncInstalledVersions(ctx context.Context, schema *config.Schema, lockPath string, report *exec.ExecReport, lg *slog.Logger) {
	lk, err := lock.Load(lockPath)
	if err != nil {
		lg.Warn("load lock for version sync", "error", err)
		return
	}
	if lk == nil {
		return
	}
	versions := make(map[string]string)
	if lk.Version == lock.CurrentVersion {
		document, err := lk.ProjectionDocument()
		if err != nil {
			lg.Warn("load universal lock projection for version sync", "error", err)
			return
		}
		for _, entry := range document.Entries {
			if entry.Identity.Version != "" {
				versions[entry.Tool.Name] = entry.Identity.Version
			}
		}
		if len(versions) == 0 {
			return
		}
	} else if len(lk.Tools) == 0 {
		return
	}
	versionFor := func(name string, tool *config.Tool, ts state.ToolState) (string, bool) {
		if lk.Version == lock.CurrentVersion {
			version, ok := versions[name]
			return version, ok
		}
		pin, ok := legacyV1PinForToolState(lk, name, tool, ts)
		if !ok {
			return "", false
		}
		version := legacyV1PinnedVersion(pin)
		return version, version != ""
	}

	ls, err := state.LoadLockedContext(ctx)
	if err != nil {
		lg.Warn("state lock for version sync", "error", err)
		return
	}
	defer func() { _ = ls.Close() }()
	st := ls.State()

	installed := make(map[string]bool, len(report.Tools))
	for _, tr := range report.Tools {
		if tr.Status == exec.StatusInstalled || tr.Status == exec.StatusAlready {
			installed[tr.Tool] = true
		}
	}

	changed := false
	// Backfill: tools installed this run with no recorded version get the pin.
	for name, ts := range st.Tools {
		if ts.Version != "" || !installed[name] {
			continue
		}
		if version, ok := versionFor(name, schema.Tools[name], ts); ok {
			ts.Version = version
			st.Tools[name] = ts
			changed = true
		}
	}

	// Mismatch warnings: already-installed tools whose known version differs
	// from the pin that would now apply.
	for _, tr := range report.Tools {
		if tr.Status != exec.StatusAlready {
			continue
		}
		ts, ok := st.Tools[tr.Tool]
		if !ok || ts.Version == "" {
			continue
		}
		version, ok := versionFor(tr.Tool, schema.Tools[tr.Tool], ts)
		if !ok || version == "" {
			continue
		}
		if state.VersionOutdated(ts.Version, version) {
			s := newCLIStyle(os.Stderr)
			s.warn("%s: installed version %s differs from pinned %s (run 'depengine upgrade')",
				tr.Tool, ts.Version, version)
		}
	}

	if changed {
		if err := ls.Save(); err != nil {
			lg.Warn("state save failed (version sync)", "error", err)
		}
	}
}
