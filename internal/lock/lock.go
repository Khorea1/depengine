// Package lock persists depengine.lock: the resolved values of the mutable
// references a schema pins.
//
// schema.toml declares intent ("install the latest release of tool X");
// depengine.lock records the concrete values resolved for that intent so
// later installs substitute them instead of re-resolving them. Lock coverage
// is method-specific; docs/support-boundary.md is the authoritative boundary.
// The lock pins:
//
//   - {latest} placeholders in URL templates (the bare version tag, not a
//     baked URL);
//   - repo-backed latest GitHub releases (repo present, release empty or
//     "latest", no branch), resolved through the GitHub releases API;
//   - checksums, including `:auto` checksums once a non-frozen install has
//     materialized them (update alone never downloads a payload to compute
//     one); and
//   - local artifact content digests;
//   - mutable direct-Git and cargo --git branch/tag selectors, resolved to a
//     concrete commit;
//   - mutable container tags, resolved to immutable registry digests;
//   - unversioned npm, pnpm, or Yarn Classic packages, resolved to the registry's latest concrete
//     package version; and
//   - candidate-scoped host package-source declarations (kind/name/url and any
//     declared Brew tap revision) as identity hashes. Source contents remain
//     unpinned unless a Brew revision is separately declared and preflighted.
//
// It does NOT pin native package versions, channels, or most ecosystem
// package versions. Direct Git, cargo --git, containers, and unversioned npm
// packages are the mutable-selector classes pinned inside legacy lock v1. On
// subsequent installs the lockfile is read and the pinned values are applied
// before adapters resolve plans: artifact pins may patch method config, while
// Git/container pins remain transient immutable state so requested selectors
// stay visible for drift reporting. Running `depengine update` re-resolves and merges into the existing
// lock, so pins the resolution skipped (e.g. a materialized `:auto` checksum)
// or did not cover (e.g. tools outside --profile) are kept.
//
// Pipeline:
//
//	schema.toml → ParseProjectSchema → resolve {latest} → patch schema → execute
//	                               ↓
//	                           depengine.lock
package lock

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"

	"github.com/pelletier/go-toml/v2"
)

// A v2 lock uses UniversalProjection as its operational resolved identity.
// Tools remains readable compatibility payload; v2 consumers must not let it
// override the universal projection. Version 1 uses Tools for legacy pins.
// V2 locks persist the canonical resolved identity in UniversalProjection.
type Lock struct {
	Version     int                `toml:"version"`
	Tools       map[string]ToolPin `toml:"tools"`
	MethodsHash map[string]string  `toml:"methods_hash,omitempty" json:"methods_hash,omitempty"`
	SourceHash  map[string]string  `toml:"source_hash,omitempty" json:"source_hash,omitempty"`
	// RecipeDigest pins the canonical content digest of the catalog recipe that
	// supplied each tool. Keys are tool names. Both lock versions can carry it.
	RecipeDigest map[string]string `toml:"recipe_digest,omitempty" json:"recipe_digest,omitempty"`
	AndroidFacts map[string]string `toml:"android_facts,omitempty" json:"android_facts,omitempty"`
	// RetentionHash binds a projected entry to its static intent and target.
	// Older v2 readers ignore this optional metadata.
	RetentionHash map[string]string `toml:"retention_hash,omitempty" json:"retention_hash,omitempty"`
	// UniversalProjection is the adapter-neutral plan.LockDocument encoded as JSON.
	// It is present in v2 lockfiles; v1 remains readable for migration.
	UniversalProjection string `toml:"universal_projection,omitempty"`
}

// ToolPin captures resolved values for legacy lock v1 compatibility. If a v2
// universal projection is present, Tools is compatibility data and cannot
// override the resolved identity in operational paths. Keys in Lock.Tools use
// the form "<toolName>/<methodKind>/<idx>" so same-kind candidates remain distinct.
type ToolPin struct {
	Latest          string `toml:"latest,omitempty"`
	Checksum        string `toml:"checksum,omitempty"` // pinned concrete checksum (e.g. "sha256:abc123...")
	Revision        string `toml:"revision,omitempty"` // immutable Git commit for branch/tag selectors
	Selector        string `toml:"selector,omitempty"` // requested Git selector, e.g. "branch:main" or "tag:v1.2.3"
	ContainerTag    string `toml:"container_tag,omitempty"`
	ContainerDigest string `toml:"container_digest,omitempty"`
	PackageVersion  string `toml:"package_version,omitempty"`  // concrete npm-registry package version
	PackageSelector string `toml:"package_selector,omitempty"` // hash of requested package and registry
}

// DefaultPath derives a stable, schema-specific lockfile path. schema.toml
// keeps its historical depengine.lock; named schemas use <filename>.lock so
// adding another schema in the same directory never redirects existing locks.
// Renaming a schema requires explicitly moving/regenerating its lock; never
// silently adopt a potentially unrelated depengine.lock.
func DefaultPath(schemaPath string) string {
	dir := filepath.Dir(schemaPath)
	name := filepath.Base(schemaPath)
	if name == config.DefaultSchemaFilename {
		return filepath.Join(dir, "depengine.lock")
	}
	return filepath.Join(dir, name+".lock")
}

// Path selects the operator-specified lock when given, otherwise the stable
// schema-derived path. Every lock consumer and writer uses this same rule.
func Path(schemaPath string, overrides ...string) string {
	if len(overrides) > 0 && overrides[0] != "" {
		return overrides[0]
	}
	return DefaultPath(schemaPath)
}

// Load reads a lock file. A missing file is NOT an error — returns nil, nil.
func Load(path string) (*Lock, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- Lock paths are explicitly selected or derived next to the project schema.
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("lock: read %s: %w", path, err)
	}
	var l Lock
	if err := toml.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("lock: parse %s: %w", path, err)
	}
	if l.Version != 1 && l.Version != CurrentVersion {
		return nil, fmt.Errorf("lock: unsupported version %d (supported: 1, %d)", l.Version, CurrentVersion)
	}
	if l.Version == 1 && l.UniversalProjection != "" {
		return nil, fmt.Errorf("lock: version 1 cannot contain a universal projection")
	}
	if l.Version == CurrentVersion {
		if _, err := l.ProjectionDocument(); err != nil {
			return nil, err
		}
	}
	for name, digest := range l.RecipeDigest {
		if strings.TrimSpace(name) != name || name == "" || strings.ContainsRune(name, '\x00') {
			return nil, fmt.Errorf("lock: invalid recipe digest tool name %q", name)
		}
		if err := validateRecipeDigest(digest); err != nil {
			return nil, fmt.Errorf("lock: invalid recipe digest for tool %q: %w", name, err)
		}
	}
	for key, pin := range l.Tools {
		if !isCanonicalKey(key) {
			return nil, fmt.Errorf("lock: invalid tool key %q; expected <tool>/<method>/<index>", key)
		}
		if err := validateGitPin(pin); err != nil {
			return nil, fmt.Errorf("lock: invalid tool pin %q: %w", key, err)
		}
		if err := validateContainerPin(pin); err != nil {
			return nil, fmt.Errorf("lock: invalid tool pin %q: %w", key, err)
		}
		if err := validatePackagePin(pin); err != nil {
			return nil, fmt.Errorf("lock: invalid tool pin %q: %w", key, err)
		}
	}
	for key := range l.SourceHash {
		if !isCanonicalKey(key) {
			return nil, fmt.Errorf("lock: invalid source identity key %q; expected <tool>/<method>/<index>", key)
		}
	}
	return &l, nil
}

// Save writes l to path, creating parent directories as needed.
func Save(path string, l *Lock) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil { // #nosec G301 -- Project lockfile parent directories are intentionally traversable.
		return fmt.Errorf("lock: mkdir: %w", err)
	}

	// Write to a temp file in the same directory (ensures same-filesystem rename).
	var f *os.File
	var tmpPath string
	var err error
	for range 10 {
		var suffix [16]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			return fmt.Errorf("lock: generate temp name: %w", err)
		}
		tmpPath = filepath.Join(dir, ".depengine-lock-"+hex.EncodeToString(suffix[:]))
		f, err = os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666) // #nosec G304,G302 -- Random exclusive temp file; preserve project lockfile sharing under umask for non-secret metadata.
		if err == nil || !os.IsExist(err) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("lock: create tmp: %w", err)
	}
	if err := toml.NewEncoder(f).Encode(l); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("lock: encode: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("lock: sync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("lock: close tmp: %w", err)
	}

	// Atomic rename — the target is never left in a partially-written state.
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("lock: rename: %w", err)
	}
	if runtime.GOOS != "windows" {
		d, err := os.Open(dir) // #nosec G304 -- Directory is derived from the selected project lockfile path.
		if err != nil {
			return fmt.Errorf("lock: open directory for sync: %w", err)
		}
		if err := d.Sync(); err != nil {
			_ = d.Close()
			return fmt.Errorf("lock: sync directory: %w", err)
		}
		if err := d.Close(); err != nil {
			return fmt.Errorf("lock: close directory: %w", err)
		}
	}

	return nil
}

// toolKey builds a stable key for Lock.Tools: "<toolName>/<methodKind>/<idx>".
// This is the canonical key shape that writers emit.
func toolKey(toolName, methodKind string, idx int) string {
	return fmt.Sprintf("%s/%s/%d", toolName, methodKind, idx)
}

// isCanonicalKey reports whether key has the canonical
// "<toolName>/<methodKind>/<idx>" shape, i.e. its last "/"-separated segment
// is the numeric method index.
func isCanonicalKey(key string) bool {
	i := strings.LastIndex(key, "/")
	if i < 0 || i == len(key)-1 {
		return false
	}
	if i == 0 || !strings.Contains(key[:i], "/") {
		return false
	}
	for _, digit := range key[i+1:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

// computeMethodsHash returns a SHA-256 hash of the tool's method kinds and
// labels, in order, with inferred (shorthand-synthesized) candidates marked.
// Used to detect reordering of same-kind methods between lock and apply, and
// to keep an inferred native fallback distinct from the same candidate
// declared explicitly: materializing the shorthand as an explicit candidate
// is an identity change a frozen lock must not silently absorb (dep-1a5 B0).
// Both forms carry a marker: a one-sided marker would leave a pre-marker
// lock for the unmarked form indistinguishable from the other form, which
// is exactly the old-lock gap. Pre-marker locks therefore fail frozen
// validation as methods-changed until `depengine update` rewrites them or
// `update --repin` rebinds the hash without moving any pin.
//
// Label is included (not just Kind) because Apply keys pins by
// "<toolName>/<kind>/<idx-within-kind>": swapping the position of two
// methods that share a Kind changes which pin each one receives, but the
// kind sequence alone is unchanged by such a swap and would not move the
// hash. Label (the TOML section key, e.g. "http-musl") is the field that
// actually distinguishes same-kind mirrors, so hashing it too makes the
// swap detectable whenever the methods are labeled.
func computeMethodsHash(methods []*config.MethodCandidate) string {
	h := sha256.New()
	for _, m := range methods {
		h.Write([]byte(m.Kind))
		h.Write([]byte{0})
		h.Write([]byte(m.Label))
		h.Write([]byte{0})
		if m.Inferred {
			h.Write([]byte("inferred"))
		} else {
			h.Write([]byte("explicit"))
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// computeSourceHash returns the requested host-source identity for one method
// candidate. Secret references are deliberately excluded: authentication is
// external to the lock contract, while kind/name/url and declared revision
// determine the host repository identity expected by the candidate.
func computeSourceHash(method *config.MethodCandidate) string {
	if method == nil || len(method.Sources) == 0 {
		return ""
	}
	h := sha256.New()
	for _, source := range method.Sources {
		h.Write([]byte(strings.ToLower(source.Kind)))
		h.Write([]byte{0})
		h.Write([]byte(strings.ToLower(source.Name)))
		h.Write([]byte{0})
		h.Write([]byte(source.URL))
		h.Write([]byte{0})
		if source.Revision != "" {
			h.Write([]byte("revision="))
			h.Write([]byte(source.Revision))
			h.Write([]byte{0})
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SnapshotRecipeDigests captures the canonical content digest of every tool
// that was supplied by a catalog recipe. Tools defined only by the project
// schema or the personal manifest have no digest and are omitted. The digest is
// computed from the recipe document before host placeholders are expanded, so
// it is identical on every host for the same recipe.
func SnapshotRecipeDigests(s *config.Schema) (map[string]string, error) {
	if s == nil {
		return nil, fmt.Errorf("lock: recipe digest requires schema")
	}
	digests := make(map[string]string)
	for name, tool := range s.Tools {
		if tool == nil {
			return nil, fmt.Errorf("lock: recipe digest requires valid tool %q", name)
		}
		digest := toolRecipeDigest(tool)
		if digest == "" {
			continue
		}
		if err := validateRecipeDigest(digest); err != nil {
			return nil, fmt.Errorf("lock: recipe digest for tool %q: %w", name, err)
		}
		digests[name] = digest
	}
	if len(digests) == 0 {
		return nil, nil
	}
	return digests, nil
}

// toolRecipeDigest returns the catalog content digest attached to a tool, or an
// empty string when the tool was not supplied by a catalog recipe.
func toolRecipeDigest(tool *config.Tool) string {
	if tool == nil || tool.Recipe == nil {
		return ""
	}
	return tool.Recipe.Digest
}

// CatalogToolNames returns the sorted names of tools whose current resolution
// came from a catalog recipe.
func CatalogToolNames(s *config.Schema) []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0)
	for name, tool := range s.Tools {
		if toolRecipeDigest(tool) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// ValidateCatalogLockVersion rejects catalog-backed legacy locks without the
// exact recipe identity. V2 retains its projection-specific validation.
func ValidateCatalogLockVersion(s *config.Schema, l *Lock) error {
	if l != nil && l.Version == CurrentVersion {
		return nil
	}
	return ValidateRecipeDigests(s, l)
}

// ValidateRecipeDigests checks the selected tools against the stored catalog
// identities, including tools that are no longer supplied by a catalog.
func ValidateRecipeDigests(s *config.Schema, l *Lock) error {
	current, err := SnapshotRecipeDigests(s)
	if err != nil {
		return err
	}
	if l == nil {
		if len(current) == 0 {
			return nil
		}
		return fmt.Errorf("lock: catalog-sourced tools require recipe digests (found missing); run 'depengine update'")
	}
	for name := range s.Tools {
		if current[name] != l.RecipeDigest[name] {
			return fmt.Errorf("lock: missing or changed recipe digest for tool %q (found v%d); run 'depengine update'", name, l.Version)
		}
	}
	return nil
}

func validateRecipeDigest(value string) error {
	const prefix = "sha256:"
	if !strings.HasPrefix(value, prefix) {
		return fmt.Errorf("must use %s<hex> syntax", prefix)
	}
	decoded, err := hex.DecodeString(strings.TrimPrefix(value, prefix))
	if err != nil {
		return fmt.Errorf("value must be hexadecimal: %w", err)
	}
	if len(decoded) != sha256.Size {
		return fmt.Errorf("sha256 digest must contain %d bytes", sha256.Size)
	}
	if strings.ToLower(value) != value {
		return fmt.Errorf("digest must be lowercase")
	}
	return nil
}

// SnapshotIntentMetadata derives requested method/source identity hashes without
// resolving mutable selectors or mutating the schema.
func SnapshotIntentMetadata(s *config.Schema) (map[string]string, map[string]string, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("lock: intent metadata requires schema")
	}
	methods := make(map[string]string)
	sources := make(map[string]string)
	for name, tool := range s.Tools {
		if tool == nil {
			return nil, nil, fmt.Errorf("lock: intent metadata requires valid tool %q", name)
		}
		if len(tool.Methods) == 0 {
			continue
		}
		for _, method := range tool.Methods {
			if method == nil {
				return nil, nil, fmt.Errorf("lock: intent metadata requires valid method for tool %q", name)
			}
		}
		methods[name] = computeMethodsHash(tool.Methods)
		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			if method == nil {
				return nil, nil, fmt.Errorf("lock: intent metadata requires valid method for tool %q", name)
			}
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			if hash := computeSourceHash(method); hash != "" {
				sources[toolKey(name, method.Kind, idx)] = hash
			}
		}
	}
	return methods, sources, nil
}

// ToolCoverageSelector decides whether a tool applies to the given host clan
// for lock-coverage purposes. The executor implements it; lock depends on this
// narrow surface instead of the execution engine.
type ToolCoverageSelector interface {
	LockToolApplies(tool *config.Tool, clan string) (bool, error)
}

// ValidateFrozen dispatches frozen validation by lock envelope version.
// Version 1 retains legacy ToolPin requirements; version 2 trusts the universal
// projection for resolved identity and checks requested method/source hashes.
//
// V1 method hashes cover candidate kind/label ordering, not every requested
// field inside a candidate; selectors outside legacy lock coverage remain
// documented as unsupported.
func ValidateFrozen(s *config.Schema, l *Lock) error {
	return ValidateFrozenForHost(s, l, nil, nil)
}

// ValidateFrozenForHost is ValidateFrozen with host facts. A v2 projection
// intentionally omits tools whose every method is excluded on this host,
// because install never consumes an entry for them; validating such a lock
// without facts would demand an entry that cannot exist. A nil facts value
// keeps the strict whole-schema requirement. When facts are supplied, selector
// must also be supplied; validation fails closed rather than assuming coverage.
func ValidateFrozenForHost(s *config.Schema, l *Lock, facts *platform.Facts, selector ToolCoverageSelector) error {
	if s == nil {
		return fmt.Errorf("lock: frozen validation requires schema")
	}
	if l == nil {
		return fmt.Errorf("lock: frozen validation requires lockfile")
	}
	if facts != nil && selector == nil {
		return fmt.Errorf("lock: host-scoped frozen validation requires a coverage selector")
	}
	if l.Version != 1 && l.Version != CurrentVersion {
		return fmt.Errorf("lock: unsupported version %d (supported: 1, %d)", l.Version, CurrentVersion)
	}
	// Coverage is demanded only of the executable target: a dependency_only
	// tool reachable solely through an edge these facts disable never runs,
	// so its candidates cannot block frozen validation. Android evidence is
	// still validated against the full schema below, so evidence that would
	// activate such an edge refuses instead of silently widening coverage.
	scoped := s
	if facts != nil {
		executable := *s
		executable.Tools = config.ExecutableTools(s.Tools, facts)
		scoped = &executable
	}
	// A no_strategy tool in the executable target can never be covered by
	// a lock of either version; name that cause before projection or
	// legacy checks, which would otherwise mask it as virtual/drift.
	names := make([]string, 0, len(scoped.Tools))
	for name := range scoped.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if scoped.Tools[name].DeclaresNoStrategy() {
			return fmt.Errorf("lock: frozen validation for tool %q: %s: no strategy declared (empty candidate_order)", name, config.ReasonNoStrategy)
		}
	}
	if l.Version == 1 {
		if err := ValidateCatalogLockVersion(scoped, l); err != nil {
			return err
		}
		return validateFrozenV1(scoped, l)
	}
	if err := l.ValidateAndroid(s, facts); err != nil {
		return err
	}
	return validateFrozenV2(scoped, l, facts, selector)
}

func validateFrozenV2(s *config.Schema, l *Lock, facts *platform.Facts, selector ToolCoverageSelector) error {
	doc, err := l.ProjectionDocument()
	if err != nil {
		return err
	}
	currentMethods, currentSources, err := SnapshotIntentMetadata(s)
	if err != nil {
		return err
	}
	currentDigests, err := SnapshotRecipeDigests(s)
	if err != nil {
		return err
	}

	projected := make(map[string]plan.LockProjection, len(doc.Entries))
	for _, entry := range doc.Entries {
		projected[entry.Tool.Name] = entry
	}
	names := make([]string, 0, len(s.Tools))
	for name := range s.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	var clan string
	if facts != nil {
		clan = platform.ResolveFamily(facts)
	}

	for _, name := range names {
		tool := s.Tools[name]
		if selector != nil && tool != nil && len(tool.Methods) != 0 {
			applies, err := selector.LockToolApplies(tool, clan)
			if err != nil {
				return fmt.Errorf("lock: frozen validation for tool %q: %w", name, err)
			}
			if !applies {
				continue
			}
		}
		currentDigest := currentDigests[name]
		storedDigest := l.RecipeDigest[name]
		switch {
		case currentDigest != "" && storedDigest == "":
			return fmt.Errorf("lock: frozen lock needs update: missing recipe digest for tool %q", name)
		case currentDigest != "" && storedDigest != currentDigest:
			return fmt.Errorf("lock: frozen lock needs update: recipe content changed for tool %q", name)
		case currentDigest == "" && storedDigest != "":
			return fmt.Errorf("lock: frozen lock needs update: tool %q is no longer sourced from a catalog recipe", name)
		}
		if len(tool.Methods) == 0 {
			continue
		}
		storedMethodHash, ok := l.MethodsHash[name]
		if !ok || storedMethodHash == "" {
			return fmt.Errorf("lock: frozen lock needs update: missing method identity for tool %q", name)
		}
		if storedMethodHash != currentMethods[name] {
			return fmt.Errorf("lock: frozen lock needs update: methods changed for tool %q", name)
		}
		entry, ok := projected[name]
		if !ok {
			return fmt.Errorf("lock: frozen lock needs update: tool %q is not present in universal projection", name)
		}
		if err := validateFrozenChecksum(tool, entry, facts); err != nil {
			return err
		}

		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			key := toolKey(name, method.Kind, idx)
			currentSourceHash := currentSources[key]
			storedSourceHash, hasStoredSourceHash := l.SourceHash[key]
			if currentSourceHash != "" {
				if !hasStoredSourceHash || storedSourceHash == "" {
					return fmt.Errorf("lock: frozen lock needs update: missing package-source identity for %q", key)
				}
				if storedSourceHash != currentSourceHash {
					return fmt.Errorf("lock: frozen lock needs update: package sources changed for %q", key)
				}
			} else if hasStoredSourceHash && storedSourceHash != "" {
				return fmt.Errorf("lock: frozen lock needs update: package sources changed for %q", key)
			}
		}
	}
	return nil
}

// MethodsHash identifies slots, not their integrity constraints. A v2
// projection stores the kind but no label, so do not guess between mirrors.
//
// An undecidable same-kind mirror (unknown is_android, whether the guard
// sits on the method or on a distribution) is discarded symmetrically: it
// cannot be the candidate this host executes, so it must not fail frozen
// validation for the projected one. The discard is recorded by name through
// the lock package's existing warning channel (the same log.Default.Warn the
// legacy v1 drift warnings use; ValidateFrozenForHost has no diagnostic
// return channel), never silent. Decidable ambiguity and invalid effective
// configuration still fail.
func validateFrozenChecksum(tool *config.Tool, entry plan.LockProjection, facts *platform.Facts) error {
	var candidates, exact []*config.MethodCandidate
	artifacts := entry.Identity.Artifacts
	for _, method := range tool.Methods {
		if method.Kind != entry.Candidate.Method {
			continue
		}
		if facts != nil {
			if method.When.NeedsAndroid(facts) {
				recordUndecidableMirror(tool, method)
				continue
			}
			if method.When != nil && !method.When.Match(facts) {
				continue
			}
			effective, err := config.SpecializeDistribution(method, facts)
			if err != nil {
				if undecidableDistribution(method, facts) {
					recordUndecidableMirror(tool, method)
					continue
				}
				return err
			}
			if effective == nil {
				continue
			}
			method = effective
		}
		candidates = append(candidates, method)
		if url, _ := method.Config["url"].(string); url != "" && len(artifacts) == 1 && url == artifacts[0].URL {
			exact = append(exact, method)
		}
	}
	// A literal URL can disambiguate same-kind mirrors. Otherwise every
	// possible candidate must agree with the projected integrity.
	if len(exact) > 0 {
		candidates = exact
	}
	for _, method := range candidates {
		sum, _ := method.Config["checksum"].(string)
		if sum == "" || strings.HasSuffix(sum, ":auto") {
			continue
		}

		if len(artifacts) != 1 || !strings.EqualFold(artifacts[0].Checksum, sum) {
			return fmt.Errorf("lock: cannot verify literal checksum for %q (%s) against frozen projection; check candidate ambiguity and run depengine update", tool.Name, method.Kind)
		}
	}
	return nil
}

// recordUndecidableMirror names a same-kind mirror discarded from frozen
// checksum validation because the Android fact needed to decide it is
// unknown on this host.
func recordUndecidableMirror(tool *config.Tool, method *config.MethodCandidate) {
	log.Default.Warn("frozen checksum: undecidable same-kind mirror discarded",
		"tool", tool.Name, "method", method.Kind, "label", method.Label,
		"reason", "missing host fact is_android")
}

// undecidableDistribution reports whether specialization failed only because
// a distribution guard needs the unknown Android fact. Two or more decidable
// matching distributions are ambiguity, not undecidability, and keep failing.
func undecidableDistribution(method *config.MethodCandidate, facts *platform.Facts) bool {
	matched := 0
	undecidable := false
	for i := range method.Distributions {
		when := method.Distributions[i].When
		if when.NeedsAndroid(facts) {
			undecidable = true
		} else if when.Match(facts) {
			matched++
		}
	}
	return undecidable && matched < 2
}
