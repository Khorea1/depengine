package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/privatepath"
)

// The host registry is a best-effort, per-user index of tracked installations
// across independent state roots. It exists because two XDG_STATE_HOME roots
// sharing one package-manager prefix cannot otherwise see each other.
//
// It is coordination evidence, not ownership: an entry is only trusted after
// the state file it names can still be read and still contains the resource.
// Losing the registry (temp cleanup, reboot) removes the ability to refuse, and
// must never be described as proof that two roots are disjoint. Callers must
// hold the host mutation lock while reading or writing it.

const (
	hostRegistryVersion = 1
	hostRegistryFile    = "host-roots.json"
	hostRegistryDirName = "depengine"
)

// hostConfigDir returns the per-user directory shared by the durable host
// registry and the cross-root host mutation lock. Independent XDG_STATE_HOME
// roots that share it can see each other's claims; the temp directory would
// not survive a reboot, and the state root is per-root by design.
func hostConfigDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve per-user config directory: %w", err)
	}
	if configDir == "" {
		return "", fmt.Errorf("resolve per-user config directory: empty path")
	}
	return filepath.Join(configDir, hostRegistryDirName), nil
}

// hostRegistryPath returns the durable per-user registry location.
func hostRegistryPath() (string, error) {
	dir, err := hostConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hostRegistryFile), nil
}

// ensureHostRegistryDir creates the registry directory for a write. Reads must
// not call it: a dry-run or any read-only query must not create filesystem
// state, and a missing registry is simply an empty one.
func ensureHostRegistryDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o700)
}

// legacyHostRegistryPath is the previous temp-backed location. Entries are
// merged when the durable registry does not exist yet, so upgrading does not
// silently forget live roots until they next run.
func legacyHostRegistryPath() string {
	root, err := privatepath.TempRoot()
	if err != nil {
		return ""
	}
	return filepath.Join(root, hostRegistryFile)
}

// HostRootTool is one managed resource recorded by a state root, used only to
// detect another root that still depends on the same declared package.
type HostRootTool struct {
	Kind         string `json:"kind"`
	Package      string `json:"package"`
	Version      string `json:"version,omitempty"`
	ObservedOnly bool   `json:"observed_only,omitempty"`
}

// HostRootRecord is one state root's published resource index.
type HostRootRecord struct {
	SchemaPath string         `json:"schema_path,omitempty"`
	Tools      []HostRootTool `json:"tools"`
	UpdatedAt  string         `json:"updated_at"`
}

type hostRegistry struct {
	Version int                       `json:"version"`
	Roots   map[string]HostRootRecord `json:"roots"`
}

func loadHostRegistry() (*hostRegistry, string, error) {
	path, err := hostRegistryPath()
	if err != nil {
		return nil, "", err
	}
	registry, err := readHostRegistryFile(path)
	if err == nil {
		return registry, path, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, path, err
	}
	if legacy := legacyHostRegistryPath(); legacy != "" {
		if merged, legacyErr := readHostRegistryFile(legacy); legacyErr == nil {
			return merged, path, nil
		}
	}
	return &hostRegistry{Version: hostRegistryVersion, Roots: map[string]HostRootRecord{}}, path, nil
}

func readHostRegistryFile(path string) (*hostRegistry, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed filename inside the validated per-user directory.
	if err != nil {
		return nil, err
	}
	var registry hostRegistry
	if err := json.Unmarshal(data, &registry); err != nil {
		return nil, fmt.Errorf("parse host registry %s: %w", path, err)
	}
	if registry.Version != hostRegistryVersion {
		return nil, fmt.Errorf("unsupported host registry version %d", registry.Version)
	}
	if registry.Roots == nil {
		registry.Roots = map[string]HostRootRecord{}
	}
	return &registry, nil
}

// RecordHostRoot publishes the resources tracked by the current state file.
// Failures are reported to the caller, which treats them as advisory: a missing
// registry may hide a cross-root conflict but never authorizes a removal.
func RecordHostRoot(st *State) error {
	if st == nil {
		return nil
	}
	statePath := DefaultPath()
	registry, _, err := loadHostRegistry()
	if err != nil {
		// Start a fresh registry rather than silently keeping unreadable data.
		registry = &hostRegistry{Version: hostRegistryVersion, Roots: map[string]HostRootRecord{}}
	}
	// Drop entries whose state file no longer exists: they cannot authorize a
	// refusal and would grow the file forever.
	for rootPath := range registry.Roots {
		if rootPath == CanonicalSchemaPath(statePath) {
			continue
		}
		if _, statErr := os.Stat(rootPath); statErr != nil {
			delete(registry.Roots, rootPath)
		}
	}
	registry.Roots[CanonicalSchemaPath(statePath)] = HostRootRecord{
		SchemaPath: CanonicalSchemaPath(st.SchemaPath),
		Tools:      hostRootTools(st),
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	return saveHostRegistry(registry)
}

func hostRootTools(st *State) []HostRootTool {
	tools := make([]HostRootTool, 0, len(st.Tools))
	for name, tracked := range st.Tools {
		kind := tracked.MethodKind
		if kind == "" {
			kind = tracked.Method
		}
		if kind == "" {
			continue
		}
		pkg, _ := tracked.Config["pkg"].(string)
		if pkg == "" {
			pkg = name
		}
		if pkg == "" {
			continue
		}
		tools = append(tools, HostRootTool{Kind: kind, Package: pkg, Version: tracked.Version, ObservedOnly: tracked.ObservedOnly})
	}
	sort.Slice(tools, func(i, j int) bool {
		if tools[i].Kind != tools[j].Kind {
			return tools[i].Kind < tools[j].Kind
		}
		if tools[i].Package != tools[j].Package {
			return tools[i].Package < tools[j].Package
		}
		return tools[i].Version < tools[j].Version
	})
	return tools
}

func saveHostRegistry(registry *hostRegistry) error {
	path, err := hostRegistryPath()
	if err != nil {
		return err
	}
	if err := ensureHostRegistryDir(path); err != nil {
		return err
	}
	if registry.Version == 0 {
		registry.Version = hostRegistryVersion
	}
	data, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".host-roots-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// ComparableVersion reports whether a version selector names exactly one
// concrete version. Empty selectors, mutable channels ("latest") and channel
// names such as "nightly" do not: two installations selected that way may
// resolve to different bytes over time.
func ComparableVersion(version string) bool {
	version = strings.TrimSpace(version)
	switch version {
	case "", "latest", "stable", "beta", "nightly", "current", "*":
		return false
	}
	return true
}

// HostRootVersionConflict describes another live state root that tracks the
// same declared kind and package in a way that cannot be proven compatible
// with the version the current operation would install. Incomparable is true
// when either side's version is not concrete: the caller must treat that as an
// unproven conflict, never as evidence of a compatible shared installation.
//
// This is declared-kind/package coordination evidence, not physical ownership;
// different kinds or packages remain unproven rather than disjoint.
type HostRootVersionConflict struct {
	StatePath    string
	SchemaPath   string
	OtherVersion string
	Incomparable bool
}

// ConflictingHostRootVersion reports another live state root that tracks the
// same declared kind and package at a version the current operation would
// change. Equal concrete versions are compatible and reported as no conflict.
func ConflictingHostRootVersion(kind, pkg, version string) (*HostRootVersionConflict, error) {
	return ConflictingHostRootVersionKinds([]string{kind}, pkg, version)
}

// ConflictingHostRootVersionKinds is ConflictingHostRootVersion over a set of
// declared kinds that mutate one physical package database (see
// native.PackageDatabaseKinds). Callers supply the set; the registry does not
// infer equivalence from labels on its own.
func ConflictingHostRootVersionKinds(kinds []string, pkg, version string) (*HostRootVersionConflict, error) {
	wanted := kindSet(kinds)
	pkg = strings.TrimSpace(pkg)
	version = strings.TrimSpace(version)
	if len(wanted) == 0 || pkg == "" {
		return nil, nil
	}
	currentPath := DefaultPath()
	current := CanonicalSchemaPath(currentPath)
	registry, _, err := loadHostRegistry()
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(registry.Roots))
	for rootPath := range registry.Roots {
		if rootPath != current {
			roots = append(roots, rootPath)
		}
	}
	sort.Strings(roots)
	for _, rootPath := range roots {
		other, loadErr := LoadFrom(rootPath)
		if loadErr != nil {
			continue
		}
		for name, tracked := range other.Tools {
			trackedKind := tracked.MethodKind
			if trackedKind == "" {
				trackedKind = tracked.Method
			}
			if !wanted[strings.TrimSpace(trackedKind)] {
				continue
			}
			trackedPkg, _ := tracked.Config["pkg"].(string)
			if strings.TrimSpace(trackedPkg) == "" {
				trackedPkg = name
			}
			if strings.TrimSpace(trackedPkg) != pkg {
				continue
			}
			otherVersion := strings.TrimSpace(tracked.Version)
			if ComparableVersion(otherVersion) && ComparableVersion(version) && otherVersion == version {
				continue
			}
			entry := registry.Roots[rootPath]
			return &HostRootVersionConflict{
				StatePath:    rootPath,
				SchemaPath:   entry.SchemaPath,
				OtherVersion: otherVersion,
				Incomparable: !ComparableVersion(otherVersion) || !ComparableVersion(version),
			}, nil
		}
	}
	return nil, nil
}

// ConflictingHostRoot reports another live state root that tracks the same
// declared kind and package. An entry is trusted only when the state file it
// names loads and still contains the resource; missing files are abandoned
// entries, and unreadable files are not evidence of a conflict.
func ConflictingHostRoot(kind, pkg string) (statePath, schemaPath string, found bool, err error) {
	return ConflictingHostRootKinds([]string{kind}, pkg)
}

// ConflictingHostRootKinds is ConflictingHostRoot over a set of declared kinds
// that mutate one physical package database.
func ConflictingHostRootKinds(kinds []string, pkg string) (statePath, schemaPath string, found bool, err error) {
	wanted := kindSet(kinds)
	pkg = strings.TrimSpace(pkg)
	if len(wanted) == 0 || pkg == "" {
		return "", "", false, nil
	}
	currentPath := DefaultPath()
	current := CanonicalSchemaPath(currentPath)
	registry, _, err := loadHostRegistry()
	if err != nil {
		return "", "", false, err
	}
	roots := make([]string, 0, len(registry.Roots))
	for rootPath := range registry.Roots {
		if rootPath != current {
			roots = append(roots, rootPath)
		}
	}
	sort.Strings(roots)
	for _, rootPath := range roots {
		other, loadErr := LoadFrom(rootPath)
		if loadErr != nil {
			continue // abandoned or unreadable: cannot confirm a conflict
		}
		for name, tracked := range other.Tools {
			trackedKind := tracked.MethodKind
			if trackedKind == "" {
				trackedKind = tracked.Method
			}
			if !wanted[strings.TrimSpace(trackedKind)] {
				continue
			}
			trackedPkg, _ := tracked.Config["pkg"].(string)
			if strings.TrimSpace(trackedPkg) == "" {
				trackedPkg = name
			}
			if strings.TrimSpace(trackedPkg) == pkg {
				entry := registry.Roots[rootPath]
				return rootPath, entry.SchemaPath, true, nil
			}
		}
	}
	return "", "", false, nil
}

// kindSet trims and deduplicates the declared kinds a caller asks about.
func kindSet(kinds []string) map[string]bool {
	if len(kinds) == 0 {
		return nil
	}
	out := make(map[string]bool, len(kinds))
	for _, kind := range kinds {
		if kind = strings.TrimSpace(kind); kind != "" {
			out[kind] = true
		}
	}
	return out
}
