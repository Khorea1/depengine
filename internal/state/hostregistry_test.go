package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useRoots points the state file and the host registry at one isolated tree.
func useRoots(t *testing.T, tmp, stateHome string) {
	t.Helper()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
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
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ConflictingHostRoot("npm", "shared"); err == nil {
		t.Fatal("corrupt registry was not reported; callers must warn, not assume disjointness")
	}
}

func TestConflictingHostRootForVersionOnlyReportsDifferentKnownVersions(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")

	useRoots(t, tmp, rootB)
	saveRoot(t, map[string]ToolState{
		"other": {Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "shared"}},
	})

	useRoots(t, tmp, rootA)
	other, _, otherVersion, found, err := ConflictingHostRootForVersion("npm", "shared", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !found || otherVersion != "1.0.0" {
		t.Fatalf("version conflict not reported: found=%v other=%q", found, otherVersion)
	}
	if !strings.Contains(other, "state-b") {
		t.Fatalf("other root = %q", other)
	}
	if _, _, _, found, err := ConflictingHostRootForVersion("npm", "shared", "1.0.0"); err != nil || found {
		t.Fatalf("same version treated as conflict: found=%v err=%v", found, err)
	}
	if _, _, _, found, err := ConflictingHostRootForVersion("npm", "shared", ""); err != nil || found {
		t.Fatalf("unknown desired version treated as conflict: found=%v err=%v", found, err)
	}
	if _, _, _, found, err := ConflictingHostRootForVersion("npm", "other", "2.0.0"); err != nil || found {
		t.Fatalf("unrelated package treated as conflict: found=%v err=%v", found, err)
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
