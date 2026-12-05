package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useRoots points the state file, host registry and host mutation lock at one
// isolated tree on every OS.
func useRoots(t *testing.T, tmp, stateHome string) {
	t.Helper()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("APPDATA", filepath.Join(tmp, "config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "cache"))
	t.Setenv("XDG_STATE_HOME", stateHome)
}

func saveRoot(t *testing.T, tools map[string]ToolState) {
	t.Helper()
	if err := Save(&State{Version: CurrentVersion, Tools: tools}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordHostRoot(loaded); err != nil {
		t.Fatal(err)
	}
}

func TestConflictingHostRootRequiresALiveOtherRoot(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootA)
	saveRoot(t, map[string]ToolState{
		"primary": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	})
	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"alias": {Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "shared"}},
	})

	useRoots(t, tmp, rootA)
	otherState, _, found, err := ConflictingHostRoot("npm", "shared")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("cross-root conflict not reported")
	}
	if want := CanonicalSchemaPath(DefaultPath()); otherState == want {
		t.Fatalf("conflict reported for the current root %q", otherState)
	}
	if otherState != CanonicalSchemaPath(filepath.Join(rootB, "depengine", "state.json")) {
		t.Fatalf("other root = %q", otherState)
	}

	// A different package is not a conflict.
	if _, _, found, err := ConflictingHostRoot("npm", "other"); err != nil || found {
		t.Fatalf("unrelated package: found=%v err=%v", found, err)
	}

	// Dropping the resource in the other root releases the conflict.
	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{})
	useRoots(t, tmp, rootA)
	if _, _, found, err := ConflictingHostRoot("npm", "shared"); err != nil || found {
		t.Fatalf("stale conflict after release: found=%v err=%v", found, err)
	}
}

func TestConflictingHostRootIgnoresAbandonedEntry(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"alias": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	})
	if err := os.Remove(DefaultPath()); err != nil {
		t.Fatal(err)
	}

	useRoots(t, tmp, rootA)
	_, _, found, err := ConflictingHostRoot("npm", "shared")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("abandoned root without a state file was treated as a live owner")
	}
}

func TestConflictingHostRootReportsUnreadableRegisteredState(t *testing.T) {
	tmp := t.TempDir()
	rootA, rootB := filepath.Join(tmp, "state-a"), filepath.Join(tmp, "state-b")
	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"alias": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	})
	path := DefaultPath()
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	registered := CanonicalSchemaPath(path)
	useRoots(t, tmp, rootA)
	if _, _, _, err := ConflictingHostRoot("npm", "shared"); err == nil || !strings.Contains(err.Error(), registered) {
		t.Fatalf("unreadable registered state was not reported with its path: %v", err)
	}
	if _, err := ConflictingHostRootVersion("npm", "shared", "2.0.0"); err == nil || !strings.Contains(err.Error(), registered) {
		t.Fatalf("version check did not report unreadable state with its path: %v", err)
	}
}

func TestConflictingHostRootReportsCorruptRegistry(t *testing.T) {
	tmp := t.TempDir()
	useRoots(t, tmp, filepath.Join(tmp, "state-a"))
	if err := Save(&State{Version: CurrentVersion}); err != nil {
		t.Fatal(err)
	}
	path, err := hostRegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ConflictingHostRoot("npm", "shared"); err == nil {
		t.Fatal("corrupt registry was not reported; callers must warn, not assume disjointness")
	}
	if _, err := ConflictingHostRootVersion("npm", "shared", "2.0.0"); err == nil {
		t.Fatal("version check accepted corrupt registry")
	}
	if err := RecordHostRoot(&State{Version: CurrentVersion}); err == nil {
		t.Fatal("publishing overwrote corrupt registry")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "not json" { // #nosec G304 -- test temp file path.
		t.Fatalf("corrupt registry was not preserved: %q, %v", got, err)
	}
}

func TestConflictingHostRootVersionOnlyAllowsProvenEqualVersions(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"other": {Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "shared"}},
	})

	useRoots(t, tmp, rootA)
	conflict, err := ConflictingHostRootVersion("npm", "shared", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if conflict == nil || conflict.OtherVersion != "1.0.0" || conflict.Incomparable {
		t.Fatalf("different concrete version not reported as comparable conflict: %+v", conflict)
	}
	if !strings.Contains(conflict.StatePath, "state-b") {
		t.Fatalf("other root = %q", conflict.StatePath)
	}
	if conflict, err := ConflictingHostRootVersion("npm", "shared", "1.0.0"); err != nil || conflict != nil {
		t.Fatalf("same concrete version treated as conflict: %+v err=%v", conflict, err)
	}
	// Non-concrete selectors cannot prove byte equality; they must fail closed.
	for _, unknown := range []string{"", "latest", "^1.0.0", "1.x", "1.2", ">=1.0.0", "1.*", "LATEST"} {
		conflict, err := ConflictingHostRootVersion("npm", "shared", unknown)
		if err != nil {
			t.Fatal(err)
		}
		if conflict == nil || !conflict.Incomparable {
			t.Fatalf("desired version %q was not treated as an unproven conflict: %+v", unknown, conflict)
		}
	}
	if conflict, err := ConflictingHostRootVersion("npm", "other", "2.0.0"); err != nil || conflict != nil {
		t.Fatalf("unrelated package treated as conflict: %+v err=%v", conflict, err)
	}
}

func TestConflictingHostRootVersionFailsClosedWhenOtherVersionIsUnknown(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"other": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	})

	useRoots(t, tmp, rootA)
	conflict, err := ConflictingHostRootVersion("npm", "shared", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if conflict == nil || !conflict.Incomparable || conflict.OtherVersion != "" {
		t.Fatalf("unknown other version was not treated as an unproven conflict: %+v", conflict)
	}
}

func TestConflictingHostRootVersionSelectorsOnEitherSide(t *testing.T) {
	for _, version := range []string{"^1.0.0", "1.x", "latest", "1.2"} {
		t.Run(version, func(t *testing.T) {
			tmp := t.TempDir()
			useRoots(t, tmp, filepath.Join(tmp, "state-b"))
			saveRoot(t, map[string]ToolState{
				"other": {Method: "npm", Version: version, Config: map[string]any{"pkg": "shared"}},
			})
			useRoots(t, tmp, filepath.Join(tmp, "state-a"))
			for _, desired := range []string{version, "1.0.0"} {
				conflict, err := ConflictingHostRootVersion("npm", "shared", desired)
				if err != nil || conflict == nil || !conflict.Incomparable || conflict.OtherVersion != version {
					t.Errorf("tracked %q desired %q: conflict = %+v, err = %v", version, desired, conflict, err)
				}
			}
		})
	}
}

func TestComparableVersionConcreteForms(t *testing.T) {
	for _, version := range []string{"1.0.0", "v1.2.3", "1.2.3-alpha.1", "1.2.3+build.7", "21.0.4-tem", "1.2.3-1.fc40", "1.2.3.4"} {
		if !ComparableVersion(version) {
			t.Errorf("concrete version %q was rejected", version)
		}
	}
}

func TestHostRegistryReadsDoNotCreateConfigState(t *testing.T) {
	tmp := t.TempDir()
	useRoots(t, tmp, filepath.Join(tmp, "state-a"))
	configDir := filepath.Join(tmp, "config")

	if _, _, found, err := ConflictingHostRoot("npm", "shared"); err != nil || found {
		t.Fatalf("empty registry: found=%v err=%v", found, err)
	}
	if conflict, err := ConflictingHostRootVersion("npm", "shared", "1.0.0"); err != nil || conflict != nil {
		t.Fatalf("empty registry: %+v err=%v", conflict, err)
	}
	if _, err := os.Stat(configDir); !os.IsNotExist(err) {
		t.Fatalf("read-only registry lookup created %q (err=%v); dry runs must not write", configDir, err)
	}
}

func TestLoadHostRegistryFallsBackToLegacyTempFile(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"alias": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	})
	durable, err := hostRegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(durable) // #nosec G304 -- fixed registry path inside the test's isolated config directory.
	if err != nil {
		t.Fatal(err)
	}
	legacy := legacyHostRegistryPath()
	if legacy == "" {
		t.Fatal("legacy registry path is empty")
	}
	if err := os.WriteFile(legacy, data, 0o600); err != nil { // #nosec G703 -- test-owned isolated legacy path.
		t.Fatal(err)
	}
	if err := os.Remove(durable); err != nil {
		t.Fatal(err)
	}

	useRoots(t, tmp, rootA)
	_, _, found, err := ConflictingHostRoot("npm", "shared")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("legacy temp registry was not read after the durable file disappeared")
	}
}

func TestLoadHostRegistryReportsCorruptLegacyFile(t *testing.T) {
	tmp := t.TempDir()
	useRoots(t, tmp, filepath.Join(tmp, "state-a"))
	legacy := legacyHostRegistryPath()
	if legacy == "" {
		t.Fatal("legacy registry path is empty")
	}
	if err := os.WriteFile(legacy, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ConflictingHostRoot("npm", "shared"); err == nil {
		t.Fatal("corrupt legacy registry was ignored")
	}
}

// The registry compares the declared kinds a caller gives it, so a set that
// names the same physical database (native and aur both write pacman) must
// match a record written by the sibling method.
func TestConflictingHostRootKindsMatchesDatabaseSiblings(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"alias": {Method: "aur", MethodKind: "aur", Version: "1.0.0", Config: map[string]any{"pkg": "shared"}},
	})

	useRoots(t, tmp, rootA)
	saveRoot(t, map[string]ToolState{
		"primary": {Method: "native", MethodKind: "native", Config: map[string]any{"pkg": "shared"}},
	})

	if _, _, found, err := ConflictingHostRoot("native", "shared"); err != nil || found {
		t.Fatalf("single-kind query must not invent equivalence: found=%v err=%v", found, err)
	}
	otherState, _, found, err := ConflictingHostRootKinds([]string{"native", "aur"}, "shared")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("database sibling record was not treated as the same resource")
	}
	if want := CanonicalSchemaPath(filepath.Join(rootB, "depengine", "state.json")); otherState != want {
		t.Fatalf("other root = %q, want %q", otherState, want)
	}

	conflict, err := ConflictingHostRootVersionKinds([]string{"native", "aur"}, "shared", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if conflict == nil || conflict.Incomparable || conflict.OtherVersion != "1.0.0" {
		t.Fatalf("version conflict = %+v, want the concrete 1.0.0 record against 2.0.0", conflict)
	}
}
