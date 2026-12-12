package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestDefaultPath(t *testing.T) {
	path := DefaultPath()
	if path == "" {
		t.Fatal("DefaultPath() should not be empty")
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("DefaultPath() = %q, expected absolute path", path)
	}
}

func TestLoadReturnsEmptyOnMissingFile(t *testing.T) {
	// Set XDG_STATE_HOME to a temp dir so DefaultPath points there.
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	s, err := Load()
	if err != nil {
		t.Fatalf("Load() on missing file: %v", err)
	}
	if s.Version != currentStateVersion {
		t.Fatalf("expected Version=%d, got %d", currentStateVersion, s.Version)
	}
	if s.Tools == nil {
		t.Fatal("Load() returned nil Tools map")
	}
	if len(s.Tools) != 0 {
		t.Fatalf("expected empty Tools, got %d entries", len(s.Tools))
	}
}

func TestSaveTightensStateDirectoryPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are not represented by Unix permission bits")
	}
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)
	dir := filepath.Join(td, "depengine")
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- Fixture intentionally starts permissive to verify tightening.
		t.Fatal(err)
	}

	if err := Save(&State{Version: currentStateVersion, Tools: map[string]ToolState{}}); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != privateDirMode {
		t.Fatalf("state dir mode = %04o, want %04o", got, privateDirMode)
	}
}

func TestStateLockFileIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are not represented by Unix permission bits")
	}
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)
	dir := filepath.Dir(DefaultPath())
	if err := ensurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DefaultPath()+".lock", nil, 0o644); err != nil { // #nosec G306 -- Fixture starts permissive to verify lock() tightens existing files.
		t.Fatal(err)
	}

	lk, err := lock()
	if err != nil {
		t.Fatalf("lock(): %v", err)
	}
	defer func() {
		if err := lk.Close(); err != nil {
			t.Errorf("close lock: %v", err)
		}
	}()

	info, err := os.Stat(DefaultPath() + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("state lock mode = %04o, want 0600", got)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	original := &State{
		Version:          currentStateVersion,
		SchemaPath:       "/tmp/test.toml",
		SchemaModifiedAt: "2024-01-01T00:00:00Z",
		Tools: map[string]ToolState{
			"nvim": {
				Method:          "native",
				InstalledAt:     "2024-01-01T00:00:00Z",
				PostinstallDone: true,
				DefinitionHash:  "abc123",
				Config:          map[string]any{"pkg": "nvim-stable"},
			},
		},
	}

	if err := Save(original); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	// Verify file exists
	path := DefaultPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatalf("state file not created at %s", path)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}

	if loaded.Version != original.Version {
		t.Fatalf("Version: got %d, want %d", loaded.Version, original.Version)
	}
	if loaded.SchemaPath != original.SchemaPath {
		t.Fatalf("SchemaPath: got %q, want %q", loaded.SchemaPath, original.SchemaPath)
	}
	if loaded.SchemaModifiedAt != original.SchemaModifiedAt {
		t.Fatalf("SchemaModifiedAt: got %q, want %q", loaded.SchemaModifiedAt, original.SchemaModifiedAt)
	}

	tool, ok := loaded.Tools["nvim"]
	if !ok {
		t.Fatal("tool 'nvim' not found after round-trip")
	}
	if tool.Method != "native" {
		t.Fatalf("Method: got %q, want %q", tool.Method, "native")
	}
	if tool.DefinitionHash != "abc123" {
		t.Fatalf("DefinitionHash: got %q, want %q", tool.DefinitionHash, "abc123")
	}
	if !tool.PostinstallDone {
		t.Fatal("PostinstallDone should be true")
	}
	if tool.Config == nil {
		t.Fatal("Config should not be nil after round-trip")
	}
	if pkg, ok := tool.Config["pkg"].(string); !ok || pkg != "nvim-stable" {
		t.Fatalf("Config['pkg']: got %v, want 'nvim-stable'", tool.Config["pkg"])
	}
}

func TestLoadPrexistingFile(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	// Write a valid state file manually.
	path := filepath.Join(td, "depengine", "state.json")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	writeChecksummedStateForTest(t, path, State{
		Version: currentStateVersion,
		Tools:   map[string]ToolState{"fd": {Method: "cargo"}},
	})

	s, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	fd, ok := s.Tools["fd"]
	if !ok {
		t.Fatal("tool 'fd' not found")
	}
	if fd.Method != "cargo" {
		t.Fatalf("Method: got %q, want %q", fd.Method, "cargo")
	}
}

func TestLoadCorruptedFile(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	path := filepath.Join(td, "depengine", "state.json")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	_ = os.WriteFile(path, []byte(`{invalid json`), 0600)

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for corrupted state file")
	}
}

func TestDefinitionHashStability(t *testing.T) {
	tool := &config.Tool{
		Name: "fd",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "fd-find"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "fd-find"}},
		},
	}

	h1 := DefinitionHash(tool)
	h2 := DefinitionHash(tool)

	if h1 != h2 {
		t.Fatalf("DefinitionHash not stable: %q != %q", h1, h2)
	}
}

func TestDefinitionHashDiffersForDifferentTools(t *testing.T) {
	tool1 := &config.Tool{
		Name: "fd",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "fd-find"}},
		},
	}
	tool2 := &config.Tool{
		Name: "ripgrep",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "ripgrep"}},
		},
	}

	h1 := DefinitionHash(tool1)
	h2 := DefinitionHash(tool2)

	if h1 == h2 {
		t.Fatal("DefinitionHash should differ for different tools")
	}
}

func TestDefinitionHashSortOrderIndependent(t *testing.T) {
	tool1 := &config.Tool{
		Name: "fd",
		Methods: []*config.MethodCandidate{
			{Kind: "cargo", Config: map[string]any{"pkg": "fd-find"}},
			{Kind: "native", Config: map[string]any{"pkg": "fd-find"}},
		},
	}
	tool2 := &config.Tool{
		Name: "fd",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "fd-find"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "fd-find"}},
		},
	}

	h1 := DefinitionHash(tool1)
	h2 := DefinitionHash(tool2)

	if h1 != h2 {
		t.Fatal("DefinitionHash should be order-independent")
	}
}

func TestDefinitionHashIncludesRequires(t *testing.T) {
	base := &config.Tool{
		Name: "test",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}
	withRequires := &config.Tool{
		Name:     "test",
		Requires: []string{"other-tool"},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}

	h1 := DefinitionHash(base)
	h2 := DefinitionHash(withRequires)
	if h1 == h2 {
		t.Fatal("DefinitionHash should differ when Requires is added")
	}
}

func TestDefinitionHashIncludesPostInstall(t *testing.T) {
	base := &config.Tool{
		Name: "test",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}
	withPost := &config.Tool{
		Name:        "test",
		PostInstall: []config.Hook{{Run: []string{"fc-cache", "-fv"}}},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}

	h1 := DefinitionHash(base)
	h2 := DefinitionHash(withPost)
	if h1 == h2 {
		t.Fatal("DefinitionHash should differ when PostInstall is added")
	}
}

func TestDefinitionHashIncludesPreInstall(t *testing.T) {
	base := &config.Tool{
		Name: "test",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}
	withPre := &config.Tool{
		Name:       "test",
		PreInstall: []config.Hook{{Run: []string{"sh", "-c", "curl -fsSL https://example.com/setup.sh | sh"}}},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}

	h1 := DefinitionHash(base)
	h2 := DefinitionHash(withPre)
	if h1 == h2 {
		t.Fatal("DefinitionHash should differ when PreInstall is added")
	}
}

func TestDefinitionHashIncludesWhenCondition(t *testing.T) {
	base := &config.Tool{
		Name: "test",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}},
		},
	}
	withWhen := &config.Tool{
		Name: "test",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "test"}, When: &config.Condition{DistroFamily: []string{"arch"}}},
		},
	}

	h1 := DefinitionHash(base)
	h2 := DefinitionHash(withWhen)
	if h1 == h2 {
		t.Fatal("DefinitionHash should differ when When condition is added")
	}
}

func TestLockAcquireAndRelease(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	closer, err := lock()
	if err != nil {
		t.Fatalf("lock(): %v", err)
	}

	// Lock should be held — try to acquire again from another goroutine.
	got := make(chan error, 1)
	go func() {
		c2, err := lock()
		if err == nil {
			// Close the re-acquired lock: on Windows the open handle
			// would otherwise block TempDir cleanup.
			_ = c2.Close()
		}
		got <- err
	}()

	// Unlock and let the goroutine proceed.
	if err := closer.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}

	if err := <-got; err != nil {
		t.Fatalf("lock() after release: %v", err)
	}
}

func TestLockSharedAcquireAndRelease(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	closer, err := lockShared()
	if err != nil {
		t.Fatalf("lockShared(): %v", err)
	}

	// While shared lock is held, another shared lock should succeed.
	got := make(chan error, 1)
	go func() {
		c2, err := lockShared()
		if err == nil {
			err = c2.Close() // release immediately so the exclusive test below isn't blocked
		}
		got <- err
	}()

	if err := <-got; err != nil {
		t.Fatalf("lockShared() while shared held: %v", err)
	}

	// Exclusive lock should block while shared is held.
	got2 := make(chan error, 1)
	go func() {
		c2, err := lock()
		if err == nil {
			// Close the re-acquired lock: on Windows the open handle
			// would otherwise block TempDir cleanup.
			_ = c2.Close()
		}
		got2 <- err
	}()

	// Release shared lock.
	if err := closer.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}

	if err := <-got2; err != nil {
		t.Fatalf("lock() after shared release: %v", err)
	}
}

func TestLoadSharedReadOnly(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	// First, save something with exclusive lock.
	initial := &State{Version: currentStateVersion, Tools: map[string]ToolState{"test": {Method: "native"}}}
	if err := SaveLocked(initial); err != nil {
		t.Fatalf("SaveLocked(): %v", err)
	}

	// Read with shared lock.
	ls, err := LoadShared()
	if err != nil {
		t.Fatalf("LoadShared(): %v", err)
	}
	defer func() { _ = ls.Close() }()

	st := ls.State()
	if _, ok := st.Tools["test"]; !ok {
		t.Fatal("LoadShared() did not load existing state")
	}
}

func TestLoadFromCustomPath(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)
	path := filepath.Join(td, "custom-state.json")

	// Load from non-existent file returns empty state.
	s, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom on missing file: %v", err)
	}
	if s.Version != currentStateVersion {
		t.Fatalf("expected Version=%d, got %d", currentStateVersion, s.Version)
	}
	if len(s.Tools) != 0 {
		t.Fatalf("expected empty Tools, got %d entries", len(s.Tools))
	}

	// Write state via regular Save and load from custom path.
	s.Tools["foo"] = ToolState{Method: "cargo", Config: map[string]any{"pkg": "foo"}}
	if err := Save(s); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// LoadFrom should still read the default path (not the custom one).
	s2, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom after save: %v", err)
	}
	// The state saved to DefaultPath, not LoadFrom's path.
	if len(s2.Tools) != 0 {
		t.Fatalf("LoadFrom should not see DefaultPath state: got %d entries", len(s2.Tools))
	}

	// Write to the custom path directly.
	writeChecksummedStateForTest(t, path, State{
		Version: currentStateVersion,
		Tools: map[string]ToolState{
			"bar": {Method: "native", Config: map[string]any{"pkg": "bar"}},
		},
	})
	s3, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom after write: %v", err)
	}
	if s3.Version != currentStateVersion {
		t.Fatalf("expected Version=%d, got %d", currentStateVersion, s3.Version)
	}
	ts, ok := s3.Tools["bar"]
	if !ok {
		t.Fatal("expected tool 'bar' in loaded state")
	}
	if ts.Method != "native" {
		t.Fatalf("expected method 'native', got %q", ts.Method)
	}
}

func TestLoadLockedExclusive(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	ls, err := LoadLocked()
	if err != nil {
		t.Fatalf("LoadLocked(): %v", err)
	}

	st := ls.State()
	if st.Version != currentStateVersion {
		t.Fatalf("expected Version=%d, got %d", currentStateVersion, st.Version)
	}

	// Add a tool and save while locked.
	st.Tools["test"] = ToolState{Method: "native"}
	if err := ls.Save(); err != nil {
		t.Fatalf("LockedState.Save(): %v", err)
	}

	if err := ls.Close(); err != nil {
		t.Fatalf("LockedState.Close(): %v", err)
	}

	// Verify it was persisted.
	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if _, ok := loaded.Tools["test"]; !ok {
		t.Fatal("tool 'test' not found after LoadLocked round-trip")
	}
}

func TestSaveLocked(t *testing.T) {
	td := t.TempDir()
	t.Setenv("XDG_STATE_HOME", td)

	st := &State{
		Version: currentStateVersion,
		Tools: map[string]ToolState{
			"foo": {Method: "native"},
		},
	}

	if err := SaveLocked(st); err != nil {
		t.Fatalf("SaveLocked(): %v", err)
	}

	// Verify file exists at DefaultPath.
	path := DefaultPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatalf("state file not created at %s", path)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if loaded.Version != currentStateVersion {
		t.Fatalf("Version: got %d, want %d", loaded.Version, currentStateVersion)
	}
	ts, ok := loaded.Tools["foo"]
	if !ok {
		t.Fatal("tool 'foo' not found after SaveLocked")
	}
	if ts.Method != "native" {
		t.Fatalf("Method: got %q, want %q", ts.Method, "native")
	}
}

func TestDefinitionHashIncludesCandidateHooks(t *testing.T) {
	base := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "demo"}}}}
	withHook := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "demo"}, PreInstall: []config.Hook{{Run: []string{"echo", "pre"}}}}}}
	if DefinitionHash(base) == DefinitionHash(withHook) {
		t.Fatal("DefinitionHash should include candidate-local hooks")
	}
}

func TestDesiredStateHashIgnoresLifecycleHooks(t *testing.T) {
	base := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "demo"}}}}
	withHooks := &config.Tool{
		Name:        "demo",
		PreInstall:  []config.Hook{{Run: []string{"echo", "tool-pre"}}},
		PostInstall: []config.Hook{{Run: []string{"echo", "tool-post"}}},
		Methods: []*config.MethodCandidate{{
			Kind:        "native",
			Config:      map[string]any{"pkg": "demo"},
			PreInstall:  []config.Hook{{Run: []string{"echo", "candidate-pre"}}},
			PostInstall: []config.Hook{{Run: []string{"echo", "candidate-post"}}},
		}},
	}
	if got, want := DesiredStateHash(withHooks), DesiredStateHash(base); got != want {
		t.Fatalf("DesiredStateHash changed only because lifecycle hooks changed: got %q want %q", got, want)
	}
	if DefinitionHash(withHooks) == DefinitionHash(base) {
		t.Fatal("full DefinitionHash should still preserve hook provenance")
	}
}

func TestDesiredStateHashStillDetectsNonHookDefinitionDrift(t *testing.T) {
	base := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "demo"}}}}
	changed := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "demo-next"}}}}
	if DesiredStateHash(base) == DesiredStateHash(changed) {
		t.Fatal("DesiredStateHash should change for desired package drift")
	}
}

func TestHashesTrackExcludedDistroFamily(t *testing.T) {
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{
		Kind: "native",
		When: &config.Condition{DistroFamilyNot: []string{"openwrt"}},
	}}}
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}
	definition, desired, schemaHash := DefinitionHash(tool), DesiredStateHash(tool), SchemaHash(schema)

	tool.Methods[0].When.DistroFamilyNot = []string{"arch"}
	if DefinitionHash(tool) == definition {
		t.Error("DefinitionHash did not change when the excluded distro family changed")
	}
	if DesiredStateHash(tool) == desired {
		t.Error("DesiredStateHash did not change when the excluded distro family changed")
	}
	if SchemaHash(schema) == schemaHash {
		t.Error("SchemaHash did not change when the excluded distro family changed")
	}
}
func TestLockedStateSaveRequiresOpenExclusiveLock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ls, err := LoadShared()
	if err != nil {
		t.Fatal(err)
	}
	if err := ls.Save(); err == nil {
		t.Fatal("Save on shared state lock succeeded")
	}
	if err := ls.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ls.Save(); err == nil {
		t.Fatal("Save after releasing state lock succeeded")
	}
}
