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
	// supplied each tool. Keys are tool names. It is present in v2 lockfiles
	// only: lock v1 has no catalog identity and remains byte-compatible.
	RecipeDigest map[string]string `toml:"recipe_digest,omitempty" json:"recipe_digest,omitempty"`
	// UniversalProjection is the adapter-neutral plan.LockDocument encoded as JSON.
	// It is present in v2 lockfiles; v1 remains readable for migration.
	UniversalProjection string `toml:"universal_projection,omitempty"`

	// clearGitRevision/clearContainerDigest are transient merge policy populated
	// by ResolveLegacyV1 when a previously lockable mutable selector has been removed.
	// They are never persisted.
	clearGitRevision     map[string]struct{} `toml:"-" json:"-"`
	clearContainerDigest map[string]struct{} `toml:"-" json:"-"`
	clearPackageVersion  map[string]struct{} `toml:"-" json:"-"`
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
	if name == "schema.toml" {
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
	if l.Version == 1 && len(l.RecipeDigest) > 0 {
		return nil, fmt.Errorf("lock: version 1 cannot contain recipe digests")
	}
	if l.Version == CurrentVersion {
		if _, err := l.ProjectionDocument(); err != nil {
			return nil, err
		}
		for name, digest := range l.RecipeDigest {
			if strings.TrimSpace(name) != name || name == "" || strings.ContainsRune(name, '\x00') {
				return nil, fmt.Errorf("lock: invalid recipe digest tool name %q", name)
			}
			if err := validateRecipeDigest(digest); err != nil {
				return nil, fmt.Errorf("lock: invalid recipe digest for tool %q: %w", name, err)
			}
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
// labels, in order. Used to detect reordering of same-kind methods between
// lock and apply.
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

// ValidateCatalogLockVersion enforces that catalog-sourced identity is only
// persisted in lock v2. A catalog layer combined with a missing or v1 lock
// fails closed: recipe content cannot be pinned by the legacy index-keyed
// format, so accepting it would silently drop the verification.
func ValidateCatalogLockVersion(s *config.Schema, l *Lock) error {
	names := CatalogToolNames(s)
	if len(names) == 0 {
		return nil
	}
	if l != nil && l.Version == CurrentVersion {
		return nil
	}
	version := "missing"
	if l != nil {
		version = fmt.Sprintf("v%d", l.Version)
	}
	return fmt.Errorf(
		"lock: catalog-sourced tools require lock v%d (found %s): %s; run 'depengine update' without --profile to write a complete v2 projection",
		CurrentVersion, version, strings.Join(names, ", "),
	)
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

// Merge folds the pins of an existing lock (typically the lock already on
// disk) into fresh (typically a lock just produced by ResolveLegacyV1) and returns
// the result that callers save.
//
// Tool pins merge field by field. For a pin key present in both locks, a
// non-empty field in fresh wins and an empty field in fresh keeps the value
// from existing. This matters for composite pins: ResolveLegacyV1 may rediscover
// only one field of an existing identity (lock.ApplyLegacyV1 concretizes release and
// checksum selectors before execution, and `:auto` checksums are skipped
// until materialized), so replacing a pin wholesale would silently drop the
// half it did not re-resolve. Pin keys only present in existing are carried
// over wholesale — they cover pins ResolveLegacyV1 deliberately skips and tools
// the fresh resolution did not cover (e.g. filtered out by --profile). Pin
// keys only present in fresh are kept as resolved.
//
// Ownership and nil behavior: when fresh is non-nil, Merge mutates fresh's
// Tools map and returns fresh; existing is never modified, and its pin values
// are copied rather than aliased. When fresh is nil, existing is returned
// unchanged (nil when both are nil).
//
// MethodsHash and SourceHash are intentionally not merged — fresh's maps pass
// through untouched (or existing's, in the fresh-nil case above). Callers
// apply their own identity policy: a regular install must not bless changed
// method/source identity, while `depengine update` accepts freshly resolved
// identity. That policy belongs to each caller, not to the pin merge.
//
// Version and UniversalProjection are preserved: when the existing lock is v2
// and the fresh resolution carries no projection (ResolveLegacyV1 only produces
// legacy v1 pins; promotion to v2 happens via SetProjection in update), the
// merged result keeps the existing v2 version and projection verbatim.
// Install must not regenerate or drop the universal projection — update is
// the operation that accepts/recalculates identity. When fresh already
// carries a projection, it wins.
func Merge(existing, fresh *Lock) *Lock {
	if fresh == nil {
		return existing
	}
	if existing == nil {
		return fresh
	}
	if fresh.Tools == nil {
		fresh.Tools = make(map[string]ToolPin, len(existing.Tools))
	}
	for key, oldPin := range existing.Tools {
		newPin, ok := fresh.Tools[key]
		_, clearRevision := fresh.clearGitRevision[key]
		_, clearContainer := fresh.clearContainerDigest[key]
		_, clearPackage := fresh.clearPackageVersion[key]
		if !ok && !clearRevision && !clearContainer && !clearPackage {
			fresh.Tools[key] = oldPin
			continue
		}
		if newPin.Latest == "" {
			newPin.Latest = oldPin.Latest
		}
		if newPin.Checksum == "" {
			newPin.Checksum = oldPin.Checksum
		}
		if !clearRevision {
			if newPin.Revision == "" {
				newPin.Revision = oldPin.Revision
			}
			if newPin.Selector == "" {
				newPin.Selector = oldPin.Selector
			}
		}
		if !clearContainer {
			if newPin.ContainerTag == "" {
				newPin.ContainerTag = oldPin.ContainerTag
			}
			if newPin.ContainerDigest == "" {
				newPin.ContainerDigest = oldPin.ContainerDigest
			}
		}
		if !clearPackage {
			if newPin.PackageVersion == "" {
				newPin.PackageVersion = oldPin.PackageVersion
			}
			if newPin.PackageSelector == "" {
				newPin.PackageSelector = oldPin.PackageSelector
			}
		}
		if toolPinEmpty(newPin) {
			delete(fresh.Tools, key)
		} else {
			fresh.Tools[key] = newPin
		}
	}
	if existing.Version == CurrentVersion && existing.UniversalProjection != "" && fresh.UniversalProjection == "" {
		fresh.Version = CurrentVersion
		fresh.UniversalProjection = existing.UniversalProjection
	}
	// Recipe digests belong to the v2 projection. Install never re-resolves
	// catalog content, so the existing map is preserved verbatim; update
	// supplies a fresh map and wins.
	if existing.Version == CurrentVersion && len(existing.RecipeDigest) > 0 && len(fresh.RecipeDigest) == 0 {
		fresh.RecipeDigest = cloneStringMap(existing.RecipeDigest)
	}
	return fresh
}

// ValidateFrozen dispatches frozen validation by lock envelope version.
// Version 1 retains legacy ToolPin requirements; version 2 trusts the universal
// projection for resolved identity and checks requested method/source hashes.
//
// V1 method hashes cover candidate kind/label ordering, not every requested
// field inside a candidate; selectors outside legacy lock coverage remain
// documented as unsupported.
func ValidateFrozen(s *config.Schema, l *Lock) error {
	return ValidateFrozenForHost(s, l, nil)
}

// ValidateFrozenForHost is ValidateFrozen with host facts. A v2 projection
// intentionally omits tools whose every method is excluded on this host,
// because install never consumes an entry for them; validating such a lock
// without facts would demand an entry that cannot exist. A nil facts value
// keeps the strict whole-schema requirement.
func ValidateFrozenForHost(s *config.Schema, l *Lock, facts *platform.Facts) error {
	if s == nil {
		return fmt.Errorf("lock: frozen validation requires schema")
	}
	if l == nil {
		return fmt.Errorf("lock: frozen validation requires lockfile")
	}
	if l.Version != 1 && l.Version != CurrentVersion {
		return fmt.Errorf("lock: unsupported version %d (supported: 1, %d)", l.Version, CurrentVersion)
	}
	if l.Version == 1 {
		if err := ValidateCatalogLockVersion(s, l); err != nil {
			return err
		}
		return validateFrozenV1(s, l)
	}
	return validateFrozenV2(s, l, facts)
}

func validateFrozenV2(s *config.Schema, l *Lock, facts *platform.Facts) error {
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

	projected := make(map[string]struct{}, len(doc.Entries))
	for _, entry := range doc.Entries {
		projected[entry.Tool.Name] = struct{}{}
	}
	names := make([]string, 0, len(s.Tools))
	for name := range s.Tools {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		tool := s.Tools[name]
		// A tool that no declared method can install on this host is outside
		// the install closure, so the projection legitimately omits it.
		if facts != nil && tool != nil && !config.ToolAppliesToHost(tool, facts) {
			continue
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
		if _, ok := projected[name]; !ok {
			return fmt.Errorf("lock: frozen lock needs update: tool %q is not present in universal projection", name)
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
