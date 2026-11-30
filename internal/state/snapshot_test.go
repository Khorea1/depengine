package state

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadSnapshotRejectsMissingFile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	if _, err := LoadSnapshot(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadSnapshot(%q) error = %v, want not-exist", missing, err)
	}
	if st, err := LoadFrom(missing); err != nil || len(st.Tools) != 0 {
		t.Fatalf("LoadFrom(%q) = %v, %v; want empty state", missing, st, err)
	}
}

func TestSaveSnapshotCreatesFile(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	// Save a state first.
	st := &State{
		Version: currentStateVersion,
		Tools: map[string]ToolState{
			"test": {Method: "native"},
		},
	}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}

	info, err := SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot(): %v", err)
	}
	if info == nil {
		t.Fatal("SaveSnapshot() returned nil")
	}
	if info.ToolCount != 1 {
		t.Fatalf("expected 1 tool, got %d", info.ToolCount)
	}

	// Verify file exists.
	if _, err := os.Stat(info.Path); os.IsNotExist(err) {
		t.Fatalf("snapshot file not created at %s", info.Path)
	}
}

func TestSaveSnapshotTightensDirectoryPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are not represented by Unix permission bits")
	}
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)
	dir := filepath.Join(td, "depengine", "snapshots")
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- Fixture intentionally starts permissive to verify tightening.
		t.Fatal(err)
	}

	if _, err := SaveSnapshot(); err != nil {
		t.Fatalf("SaveSnapshot(): %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != privateDirMode {
		t.Fatalf("snapshot dir mode = %04o, want %04o", got, privateDirMode)
	}
}

func TestSaveSnapshotNoExistingState(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	// No state file exists yet.
	info, err := SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot() without state: %v", err)
	}
	if info == nil {
		t.Fatal("SaveSnapshot() returned nil")
	}
	if info.ToolCount != 0 {
		t.Fatalf("expected 0 tools, got %d", info.ToolCount)
	}

	// Verify file exists.
	if _, err := os.Stat(info.Path); os.IsNotExist(err) {
		t.Fatalf("snapshot file not created at %s", info.Path)
	}
}

func TestListSnapshotsOrder(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	// Save initial state.
	st := &State{
		Version: currentStateVersion,
		Tools: map[string]ToolState{
			"a": {Method: "native"},
		},
	}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}

	info1, err := SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	// Add another tool and save another snapshot.
	st.Tools["b"] = ToolState{Method: "cargo"}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}

	info2, err := SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// List should return newest first.
	snaps, err := ListSnapshots()
	if err != nil {
		t.Fatalf("ListSnapshots(): %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snaps))
	}
	if snaps[0].Path != info2.Path {
		t.Fatal("expected newest snapshot first")
	}
	if snaps[1].Path != info1.Path {
		t.Fatal("expected oldest snapshot second")
	}
}

func TestLoadSnapshot(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	st := &State{
		Version: currentStateVersion,
		Tools: map[string]ToolState{
			"test": {Method: "native"},
		},
	}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}

	info, err := SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadSnapshot(info.Path)
	if err != nil {
		t.Fatalf("LoadSnapshot(): %v", err)
	}
	if _, ok := loaded.Tools["test"]; !ok {
		t.Fatal("tool 'test' not found in loaded snapshot")
	}
}

func TestListSnapshotsIgnoresSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated Windows privileges")
	}
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)
	dir := snapshotDir()
	if err := ensurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(td, "outside.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"tools":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "state-20260101T000000.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	snaps, err := ListSnapshots()
	if err != nil {
		t.Fatalf("ListSnapshots(): %v", err)
	}
	if len(snaps) != 0 {
		t.Fatalf("ListSnapshots() returned %d entries for a symlink fixture, want 0", len(snaps))
	}
}

func TestListSnapshotsEmpty(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	snaps, err := ListSnapshots()
	if err != nil {
		t.Fatalf("ListSnapshots() on empty dir: %v", err)
	}
	if len(snaps) != 0 {
		t.Fatalf("expected 0 snapshots, got %d", len(snaps))
	}
}
