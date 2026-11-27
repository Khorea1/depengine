package app

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/validate"
)

type ExitError struct {
	Code int
}

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

func exitWithCode(code int) error { return &ExitError{Code: code} }

// schemaNotFoundGuidance is the single next step for a missing project
// schema. Every schema-consuming command prints it verbatim.
const schemaNotFoundGuidance = "Run 'depengine init' to create one, or point --schema to an existing file."

// schemaNotFoundError is the canonical missing-schema diagnostic. Keeping one
// type and one exit code means scripts and humans see the same answer no
// matter which command surfaced the condition.
type schemaNotFoundError struct{ path string }

func (e *schemaNotFoundError) Error() string {
	return fmt.Sprintf("schema %s not found", e.path)
}

// Unwrap exposes the missing file as os.ErrNotExist for callers that still
// classify with errors.Is.
func (e *schemaNotFoundError) Unwrap() error { return os.ErrNotExist }

func schemaNotFound(path string) error { return &schemaNotFoundError{path: path} }

// presentSchemaLoadError renders a failed project load. A missing schema gets
// the canonical message, guidance, and exit code 2 on every command; other
// failures keep their existing classification. jsonMode emits the same
// validation object `validate --json` uses, so machine consumers parse one
// shape.
func presentSchemaLoadError(err error, jsonMode bool) error {
	return presentSchemaLoadErrorFor("error", err, jsonMode)
}

// presentSchemaLoadErrorFor is presentSchemaLoadError with the command name
// carried into the machine-output envelope.
func presentSchemaLoadErrorFor(command string, err error, jsonMode bool) error {
	var missing *schemaNotFoundError
	if !errors.As(err, &missing) {
		log.Default.Error("load schema", "error", err)
		return exitWithCode(exitCodeForError(err))
	}
	if jsonMode {
		out := jsonOutput{Errors: []validate.ValidationError{{
			Code:    validate.ErrSchemaNotFound,
			Field:   "schema",
			Message: missing.Error(),
		}}}
		if encErr := writeMachineOutput(os.Stdout, command, out); encErr != nil {
			fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", encErr)
			return exitWithCode(3)
		}
		return exitWithCode(2)
	}
	fmt.Fprintf(os.Stderr, "error: %s\n", missing.Error())
	fmt.Fprintf(os.Stderr, "%s\n", schemaNotFoundGuidance)
	return exitWithCode(2)
}

// confirmationAccepted centralizes the non-interactive part of confirmation
// prompts so command workflows can test it without spawning the CLI binary.
func confirmationAccepted(input io.Reader) bool {
	line, _ := bufio.NewReader(input).ReadBytes('\n')
	answer := bytes.TrimSpace(line)
	return bytes.Equal(bytes.ToLower(answer), []byte("y")) ||
		bytes.Equal(bytes.ToLower(answer), []byte("yes"))
}

// schemaCandidateNames are the filenames auto-detected as a project schema,
// in priority order. Keep this in sync with docs/*.md mentions of
// auto-detection.
var schemaCandidateNames = []string{"schema.toml", "depengine.toml", "depends.toml"}

type schemaDiscovery struct {
	Selected string
	Found    []string
}

// discoverDefaultSchema is deliberately side-effect-free. Command
// construction calls it to choose a default value; presentation of ambiguity
// happens only when a schema-consuming command is actually invoked.
func discoverDefaultSchema() schemaDiscovery {
	var found []string
	for _, c := range schemaCandidateNames {
		if _, err := os.Stat(c); err == nil {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return schemaDiscovery{Selected: "schema.toml"}
	}
	return schemaDiscovery{Selected: found[0], Found: found}
}

func defaultSchemaPath() string {
	return discoverDefaultSchema().Selected
}

type loadedProject struct {
	Schema        *config.Schema
	Facts         *platform.Facts
	Clan          string
	SchemaPath    string
	ManifestPath  string
	ManifestCount int
	ManifestAuto  bool
	CatalogRoots  []string
	CatalogCount  int
	Warnings      []config.LayerWarning
}

type projectLoadOptions struct {
	ManifestPath string
	ManifestAuto bool
	Provenance   bool
	WarningTool  string
	Catalog      *config.Catalog
}

// resolveSchemaFilePath resolves the exact schema file consumed by project
// commands. Directory inputs retain the historical <dir>/schema.toml rule,
// while every successful result is clean and absolute for state/lock identity.
func resolveSchemaFilePath(input string) (string, error) {
	if input == "" {
		return "", schemaNotFound("schema.toml")
	}
	candidate := input
	info, err := os.Stat(candidate) // #nosec G703 -- resolving the operator-supplied schema path is the function's purpose.
	if err == nil && info.IsDir() {
		candidate = filepath.Join(candidate, "schema.toml")
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	info, err = os.Stat(abs) // #nosec G703 -- the operator-selected schema path is the function's input.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", schemaNotFound(candidate)
		}
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("schema path %s is a directory", abs)
	}
	return abs, nil
}

// loadProject is the single fact-aware project loading pipeline. Project and
// manifest are expanded with the same host map and validation runs exactly
// once against the final merged schema.
func loadProject(schemaPath string, opts projectLoadOptions) (*loadedProject, error) {
	resolvedSchema, err := resolveSchemaFilePath(schemaPath)
	if err != nil {
		return nil, err
	}
	log.Default.Debug("loading schema", "path", resolvedSchema)

	facts, err := platform.GatherFacts(run.OSExecRunner{})
	if err != nil {
		return nil, err
	}
	clan := platform.ResolveFamily(facts)
	factMap := config.BuildMap(facts, clan)

	schema, err := config.ParseProjectSchema(resolvedSchema, factMap)
	if err != nil {
		return nil, err
	}

	var manifest *config.Schema
	if opts.ManifestPath != "" {
		manifest, err = config.ParseManifest(opts.ManifestPath, factMap)
		if err != nil {
			return nil, err
		}
	}

	resolution, err := config.ResolveLayers(schema, manifest, opts.Catalog, factMap, opts.Provenance)
	if err != nil {
		return nil, err
	}
	schema = resolution.Schema

	if err := config.ValidateEffectiveIntegrity(schema); err != nil {
		return nil, err
	}

	vr := validate.ValidateSchema(schema, exec.RegisteredKinds())
	if vr.HasErrors() {
		for _, validationErr := range vr.Errors {
			log.Default.Error(validationErr.Error())
		}
		return nil, &config.ParseSchemaError{Err: errors.New("schema validation failed")}
	}
	for _, warning := range vr.Warnings {
		if opts.WarningTool != "" && warning.Field != "tools."+opts.WarningTool && !strings.HasPrefix(warning.Field, "tools."+opts.WarningTool+".") {
			continue
		}
		log.Default.Warn(warning.Error())
	}

	return &loadedProject{
		Schema:        schema,
		Facts:         facts,
		Clan:          clan,
		SchemaPath:    resolvedSchema,
		ManifestPath:  opts.ManifestPath,
		ManifestCount: resolution.ManifestCount,
		ManifestAuto:  opts.ManifestAuto,
		CatalogRoots:  opts.Catalog.Sources(),
		CatalogCount:  resolution.CatalogCount,
		Warnings:      resolution.Warnings,
	}, nil
}

func (project *loadedProject) presentWarnings(tool string) {
	for _, warning := range project.Warnings {
		if tool != "" && warning.Tool != tool {
			continue
		}
		log.Default.Warn((validate.ValidationError{
			Code:    validate.WarnInertTool,
			Field:   "tools." + warning.Tool,
			Message: warning.Message,
		}).Error())
	}
}

// loadSchema preserves the older tuple API for call sites that only need a
// schema, while delegating to the canonical project loader.
func loadSchema(path string) (*config.Schema, string, *platform.Facts, error) {
	project, err := loadProject(path, projectLoadOptions{})
	if err != nil {
		return nil, "", nil, err
	}
	project.presentWarnings("")
	return project.Schema, project.Clan, project.Facts, nil
}

// newProjectExecutor wires the host-specific adapters and selection policy
// consistently for install-adjacent read-only operations.
func newProjectExecutor(schema *config.Schema, clan string, facts *platform.Facts, rn run.Runner) *exec.Executor {
	executor := exec.New()
	exec.WithRunner(rn)(executor)
	exec.WithFacts(facts)(executor)
	if schema != nil {
		exec.WithDefaultMethodOrder(schema.Defaults.MethodOrder)(executor)
		adapters := []exec.AdapterV2{exec.NewNativeAdapter(clan)}
		if helper := schema.Defaults.AurHelper; helper != "" {
			adapters = append(adapters, ecosystem.NewAURAdapter(helper))
		}
		exec.WithAdapters(adapters...)(executor)
	} else {
		exec.WithAdapters(exec.NewNativeAdapter(clan))(executor)
	}
	return executor
}

func exitCodeForError(err error) int {
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code
	}
	var schemaErr *config.ParseSchemaError
	if errors.As(err, &schemaErr) {
		return 2
	}
	var catalogErr *config.CatalogError
	if errors.As(err, &catalogErr) {
		return 2
	}
	return 3
}

// profileTags splits a --profile selector into distinct, trimmed,
// case-insensitive tags. Empty segments are ignored, matching --skip.
func profileTags(profile string) []string {
	var tags []string
	seen := make(map[string]bool)
	for _, raw := range strings.Split(profile, ",") {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
	}
	return tags
}

// toolMatchesProfile reports whether any declared tag matches any requested
// tag. Comma-separated --profile values are a union.
func toolMatchesProfile(tool *config.Tool, tags []string) bool {
	for _, tag := range tool.Tags {
		for _, want := range tags {
			if strings.EqualFold(tag, want) {
				return true
			}
		}
	}
	return false
}

// filterTools applies --only, --skip, and --profile filters to the tool map.
func filterTools(tools map[string]*config.Tool, only, skip, profile string) map[string]*config.Tool {
	wantedTags := profileTags(profile)
	skipSet := make(map[string]bool)
	for _, name := range strings.Split(skip, ",") {
		skipSet[strings.TrimSpace(name)] = true
	}
	roots := make(map[string]bool, len(tools))
	for name, tool := range tools {
		if skipSet[name] {
			continue
		}
		if tool.DependencyOnly && only != name {
			continue
		}
		if only != "" && name != only {
			continue
		}
		if profile != "" && !toolMatchesProfile(tool, wantedTags) {
			continue
		}
		roots[name] = true
	}
	filtered := make(map[string]*config.Tool, len(tools))
	queue := make([]string, 0, len(roots))
	for name := range roots {
		queue = append(queue, name)
	}
	visited := map[string]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if visited[name] {
			continue
		}
		visited[name] = true
		if t, ok := tools[name]; ok {
			if only == name && t.DependencyOnly {
				clone := *t
				clone.DependencyOnly = false
				t = &clone
			}
			filtered[name] = t
			queue = append(queue, t.Requires...)
			for _, method := range t.Methods {
				queue = append(queue, method.Requires...)
			}
		}
	}
	return filtered
}

// validateToolSelectors rejects --only/--skip/--profile values that match
// nothing in the effective schema. A selector typo used to print "nothing to
// do" and exit 0, which reads as success in CI.
func validateToolSelectors(s *config.Schema, only, skip, profile string) error {
	available := sortedToolNames(s.Tools)
	if only != "" {
		if _, ok := s.Tools[only]; !ok {
			log.Default.Error("--only matched no tool", "value", only, "available", strings.Join(available, ", "))
			return exitWithCode(2)
		}
	}
	for _, name := range strings.Split(skip, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := s.Tools[name]; !ok {
			log.Default.Error("--skip matched no tool", "value", name, "available", strings.Join(available, ", "))
			return exitWithCode(2)
		}
	}
	if profile != "" {
		tags := profileTags(profile)
		if len(tags) == 0 {
			log.Default.Error("--profile needs at least one tag", "value", profile, "available", strings.Join(sortedToolTags(s), ", "))
			return exitWithCode(2)
		}
		for _, tag := range tags {
			if !schemaHasTag(s, tag) {
				log.Default.Error("--profile matched no tool", "value", tag, "available", strings.Join(sortedToolTags(s), ", "))
				return exitWithCode(2)
			}
		}
	}
	return nil
}

// sortedToolNames is the stable tool list shown in selector errors.
func sortedToolNames(tools map[string]*config.Tool) []string {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// schemaHasTag mirrors filterTools' case-insensitive tag matching.
func schemaHasTag(s *config.Schema, tag string) bool {
	for _, tool := range s.Tools {
		for _, candidate := range tool.Tags {
			if strings.EqualFold(candidate, tag) {
				return true
			}
		}
	}
	return false
}

// sortedToolTags is the stable tag list shown when --profile matches nothing.
func sortedToolTags(s *config.Schema) []string {
	seen := make(map[string]bool)
	var tags []string
	for _, tool := range s.Tools {
		for _, tag := range tool.Tags {
			if seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	sort.Strings(tags)
	if len(tags) == 0 {
		return []string{"none declared"}
	}
	return tags
}

// printNextStep writes one contextual follow-up to stderr. Machine-readable
// and quiet runs stay clean so scripts and the per-tool detail view are not
// polluted by guidance.
func printNextStep(cs *cliStyle, quiet, jsonMode bool, hint string) {
	if quiet || jsonMode || hint == "" {
		return
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, cs.dim("Next: "+hint))
}

// loadLockfile reads, frozen-validates, and applies legacy v1 pins. V2 locks
// are decoded by universal-lock consumers and never mutate the schema through
// their compatibility ToolPin payload.
func loadLockfile(schemaPath string, s *config.Schema, frozen bool, lg *slog.Logger, override ...string) (*lock.Lock, error) {
	lockPath := lock.Path(schemaPath, override...)
	lk, err := lock.Load(lockPath)
	if err != nil {
		if frozen {
			lg.Error("--frozen-lockfile requires a readable lockfile", "path", lockPath, "error", err)
			return nil, exitWithCode(2)
		}
		lg.Warn("lockfile corrupted, continuing without lock", "path", lockPath, "error", err)
		lk = nil
	}
	if frozen && lk == nil {
		lg.Error("--frozen-lockfile requires lockfile — run 'depengine update' first", "path", lockPath)
		return nil, exitWithCode(2)
	}
	if lk != nil {
		if err := lock.ValidateCatalogLockVersion(s, lk); err != nil {
			lg.Error("lockfile cannot pin catalog recipes", "error", err)
			return nil, exitWithCode(2)
		}
	}
	if frozen {
		if err := lock.ValidateFrozen(s, lk); err != nil {
			lg.Error("--frozen-lockfile requires an up-to-date supported lock", "error", err)
			return nil, exitWithCode(2)
		}
	}
	if lk != nil {
		if lk.Version == lock.CurrentVersion {
			if _, err := lk.ProjectionDocument(); err != nil {
				return nil, fmt.Errorf("load universal lock projection: %w", err)
			}
		} else {
			lock.ApplyLegacyV1(s, lk)
		}
	}
	return lk, nil
}

// saveResolvedLegacyInstallLock persists the identity resolved before execution.
func saveResolvedLegacyInstallLock(lockPath string, resolved *lock.Lock, lg *slog.Logger, diagnose bool) {
	if resolved == nil {
		return
	}
	if err := lock.Save(lockPath, resolved); err != nil {
		lg.Warn("save lock", "error", err)
		return
	}
	if diagnose {
		lg.Debug("lock saved", "path", lockPath, "pinned", len(resolved.Tools))
	}
}

// validateInstallPackageLockIdentity rejects stale mutable package identity before any remote
// resolution. This closes the failure path where resolving the new selector
// itself fails and install might otherwise continue without a concrete pin.
func validateInstallPackageLockIdentity(s *config.Schema, l *lock.Lock) error {
	if s == nil || l == nil {
		return nil
	}
	if l.Version == lock.CurrentVersion {
		return nil
	}
	for name, tool := range s.Tools {
		if tool == nil {
			continue
		}
		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			if method == nil {
				continue
			}
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			if method.Kind != "npm" && method.Kind != "pnpm" && method.Kind != "yarn" {
				continue
			}
			key := fmt.Sprintf("%s/%s/%d", name, method.Kind, idx)
			pin, ok := l.Tools[key]
			if !ok || pin.PackageSelector == "" {
				continue
			}
			if !lock.MatchesPackagePin(name, method, pin) {
				return fmt.Errorf("lock: package, registry, or version request changed for %q; run 'depengine update' to accept the change", key)
			}
		}
	}
	return nil
}

// mergeInstallLock preserves the existing lock's identity hashes while adding
// newly resolved pin fields. Only an explicit update may accept identity drift.
// A changed package identity is rejected before merge so install cannot
// silently execute an unpinned request while retaining the stale lock identity.
// A v2 universal projection is preserved verbatim: install consumes it but
// never regenerates it — update is the operation that accepts/recalculates
// identity. Partial/profile installs therefore keep projection entries for
// tools outside the current resolution scope.
func mergeInstallLock(oldLock, newLock *lock.Lock) (*lock.Lock, error) {
	if oldLock != nil && newLock != nil {
		for key, oldPin := range oldLock.Tools {
			if oldPin.PackageSelector == "" {
				continue
			}
			freshPin, ok := newLock.Tools[key]
			if !ok || freshPin.PackageSelector == "" || freshPin.PackageSelector == oldPin.PackageSelector {
				continue
			}
			return nil, fmt.Errorf("lock: package or registry changed for %q; run 'depengine update' to accept the change", key)
		}
	}
	newLock = lock.Merge(oldLock, newLock)
	if oldLock == nil {
		return newLock, nil
	}
	// Preserve the v2 universal projection verbatim. lock.Merge already does
	// this when fresh carries no projection — the only shape ResolveLegacyV1
	// produces today, so install always keeps the existing projection here.
	// A projection carried by fresh would win instead (as in lock.Merge);
	// install never regenerates one either way.
	if oldLock.Version == lock.CurrentVersion && oldLock.UniversalProjection != "" {
		if newLock.UniversalProjection == "" {
			newLock.UniversalProjection = oldLock.UniversalProjection
		}
		newLock.Version = lock.CurrentVersion
	}
	for name, oldHash := range oldLock.MethodsHash {
		newHash, exists := newLock.MethodsHash[name]
		if !exists || newHash != oldHash {
			newLock.MethodsHash[name] = oldHash
		}
	}
	if newLock.SourceHash == nil {
		newLock.SourceHash = make(map[string]string, len(oldLock.SourceHash))
	}
	for key, oldHash := range oldLock.SourceHash {
		newHash, exists := newLock.SourceHash[key]
		if !exists || newHash != oldHash {
			newLock.SourceHash[key] = oldHash
		}
	}
	for key := range newLock.SourceHash {
		if _, existed := oldLock.SourceHash[key]; existed {
			continue
		}
		if _, toolWasLocked := oldLock.MethodsHash[lockCandidateToolName(key)]; toolWasLocked {
			delete(newLock.SourceHash, key)
		}
	}
	return newLock, nil
}

func lockCandidateToolName(key string) string {
	last := strings.LastIndexByte(key, '/')
	if last <= 0 {
		return ""
	}
	previous := strings.LastIndexByte(key[:last], '/')
	if previous <= 0 {
		return ""
	}
	return key[:previous]
}

// hasLatestPlaceholders checks whether any validated method needs a latest
// release resolved. Repository-backed methods are identified by their resolved
// config shape rather than by method kind. Used by install to decide whether
// auto-resolution is needed when no lockfile exists.
// hasLockableMutableSelectors reports whether first install must create a lock
// for a mutable selector that legacy lock v1 can make immutable: direct Git or
// Cargo Git branch/tag selectors, container tags, and plain unversioned npm, pnpm, or Yarn Classic packages.
func hasLockableMutableSelectors(s *config.Schema) bool {
	for _, tool := range s.Tools {
		for _, method := range tool.Methods {
			if method == nil {
				continue
			}
			if method.Kind == "npm" || method.Kind == "pnpm" || method.Kind == "yarn" {
				if version, _ := method.Config["version"].(string); version == "" {
					pkg, _ := method.Config["pkg"].(string)
					if pkg == "" {
						pkg = tool.Name
					}
					if ecosystem.IsNPMRegistryPackage(pkg) {
						return true
					}
				}
				continue
			}
			if method.Kind == "container" {
				if digest, _ := method.Config["digest"].(string); digest == "" {
					return true
				}
				continue
			}
			if method.Kind != "git" && method.Kind != "cargo" {
				continue
			}
			if method.Kind == "cargo" {
				if source, _ := method.Config["git"].(string); source == "" {
					continue
				}
			}
			branch, _ := method.Config["branch"].(string)
			tag, _ := method.Config["tag"].(string)
			if branch != "" || tag != "" {
				return true
			}
		}
	}
	return false
}

// catalogCountText formats the catalog layer's recipe count for diagnostics.
func catalogCountText(n int) string {
	if n == 1 {
		return "1 recipe"
	}
	return fmt.Sprintf("%d recipes", n)
}

func hasLatestPlaceholders(s *config.Schema) bool {
	for _, tool := range s.Tools {
		for _, method := range tool.Methods {
			if _, hasRepo := method.Config["repo"]; hasRepo {
				branch, _ := method.Config["branch"].(string)
				release, _ := method.Config["release"].(string)
				if branch == "" && (release == "" || release == "latest") {
					return true
				}
			}
			if url, ok := method.Config["url"].(string); ok && strings.Contains(url, "{latest}") {
				return true
			}
		}
	}
	return false
}
