package app

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/state"
)

func TestScopedRemoveAllOnlyTargetsSchemaOwnedRecords(t *testing.T) {
	dir := t.TempDir()
	ownerA := state.CanonicalSchemaPath(filepath.Join(dir, "a", "schema.toml"))
	ownerB := state.CanonicalSchemaPath(filepath.Join(dir, "b", "schema.toml"))
	st := &state.State{Tools: map[string]state.ToolState{
		"from-a": {Method: "npm", MethodKind: "npm", OwnerSchemaPath: ownerA},
		"from-b": {Method: "npm", MethodKind: "npm", OwnerSchemaPath: ownerB},
		"legacy": {Method: "npm", MethodKind: "npm"},
	}}
	all, only, empty := true, false, ""
	targets := collectRemovalTargets(st, &all, &empty, nil, ownerA)
	if want := map[string]bool{"from-a": true}; !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
	if preserved := preservedByOwnership(st, targets, ownerA); !reflect.DeepEqual(preserved, []string{"from-b", "legacy"}) {
		t.Fatalf("preserved = %v, want other schema and legacy records", preserved)
	}
	if only {
		t.Fatal("unreachable: keeps --only flag addressable")
	}
}

func TestCrossProjectSingleRemovalIsRefused(t *testing.T) {
	ownerA := state.CanonicalSchemaPath("/projects/a/schema.toml")
	ownerB := state.CanonicalSchemaPath("/projects/b/schema.toml")
	st := &state.State{Tools: map[string]state.ToolState{
		"from-b": {Method: "npm", MethodKind: "npm", OwnerSchemaPath: ownerB},
	}}
	sess := &removeSession{
		ctx:            context.Background(),
		state:          st,
		schemaOwner:    ownerA,
		schemaTools:    map[string]*config.Tool{},
		dryRun:         true,
		removedThisRun: map[string]bool{},
	}
	if sess.removeSingleTool("from-b") {
		t.Fatal("removal succeeded for a record owned by another schema")
	}
	if len(st.Tools) != 1 {
		t.Fatalf("refused removal mutated state: %+v", st.Tools)
	}
}

func TestCrossProjectBlockerAllowsDeclaredToolAndLegacyRecord(t *testing.T) {
	ownerA := state.CanonicalSchemaPath("/projects/a/schema.toml")
	ownerB := state.CanonicalSchemaPath("/projects/b/schema.toml")
	sess := &removeSession{schemaOwner: ownerA, schemaTools: map[string]*config.Tool{"declared": {Name: "declared"}}}
	if detail := sess.crossProjectRemovalBlocker("declared", state.ToolState{OwnerSchemaPath: ownerB}); detail != "" {
		t.Fatalf("declared tool was blocked: %s", detail)
	}
	if detail := sess.crossProjectRemovalBlocker("legacy", state.ToolState{}); detail != "" {
		t.Fatalf("legacy record was blocked without evidence: %s", detail)
	}
	if detail := sess.crossProjectRemovalBlocker("foreign", state.ToolState{OwnerSchemaPath: ownerB}); detail == "" {
		t.Fatal("foreign record was not blocked")
	}
	unscoped := &removeSession{schemaTools: map[string]*config.Tool{}}
	if detail := unscoped.crossProjectRemovalBlocker("from-b", state.ToolState{OwnerSchemaPath: ownerB}); detail != "" {
		t.Fatalf("host-scoped removal without --schema was blocked: %s", detail)
	}
}

func TestCrossStateRemovalIsRefusedWhileAnotherRootTracksPackage(t *testing.T) {
	tmp := t.TempDir()
	rootA := filepath.Join(tmp, "state-a")
	rootB := filepath.Join(tmp, "state-b")
	t.Setenv("TMPDIR", tmp)

	t.Setenv("XDG_STATE_HOME", rootB)
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"alias": {Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	other, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.RecordHostRoot(other); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_STATE_HOME", rootA)
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"primary": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	sess := &removeSession{
		ctx:            context.Background(),
		state:          st,
		dryRun:         true,
		removedThisRun: map[string]bool{},
	}
	if sess.removeSingleTool("primary") {
		t.Fatal("removal succeeded while another live state root tracks the package")
	}
	if len(st.Tools) != 1 {
		t.Fatalf("refused removal mutated state: %+v", st.Tools)
	}
	if detail := sess.crossStateRemovalBlocker("primary", st.Tools["primary"]); detail == "" {
		t.Fatal("blocker did not report the other root")
	} else if !strings.Contains(detail, state.CanonicalSchemaPath(rootB)) {
		// The registry stores canonical paths; on Windows that expands the
		// short 8.3 form of the temp directory the test received.
		t.Fatalf("blocker does not name the other state root: %s", detail)
	}
}

func TestCrossStateRefusesDefaultPackageRemovalAndUndo(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-b"))
	other := &state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"alias": {Method: "cargo", MethodKind: "cargo", Config: map[string]any{"pkg": "shared"}},
	}}
	if err := state.Save(other); err != nil {
		t.Fatal(err)
	}
	if err := state.RecordHostRoot(other); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-a"))
	st := &state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"shared": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml"},
	}}
	adapter := &recordingRemoveAdapter{}
	sess := testRemoveSession(st, "shared")
	exec.WithAdapters(adapter)(sess.executor)
	for _, dry := range []bool{false, true} {
		sess.dryRun = dry
		if sess.removeSingleTool("shared") || adapter.called {
			t.Fatalf("remove (dry=%t) bypassed the cross-root conflict", dry)
		}
	}
	_, succeeded, failed := removeUndoTools(context.Background(), []string{"shared"}, st, sess.executor, "")
	if !failed || succeeded["shared"] || adapter.called {
		t.Fatal("undo bypassed the cross-root conflict")
	}
	if _, ok := st.Tools["shared"]; !ok {
		t.Fatal("refused removal discarded tracking")
	}
}

func TestUndoRefusesCrossStateRemoval(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))

	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-b"))
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"other": {Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	other, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.RecordHostRoot(other); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-a"))
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"added": {Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, succeeded, failed := removeUndoTools(context.Background(), []string{"added"}, st, exec.New(), "linux")
	if !failed || succeeded["added"] {
		t.Fatalf("undo accepted a cross-state removal: failed=%v succeeded=%v", failed, succeeded)
	}
	if len(st.Tools) != 1 {
		t.Fatalf("refused undo mutated state: %+v", st.Tools)
	}
}

// AUR helpers install into pacman's database. A record written by the aur
// method must therefore block a native pacman removal of the same package,
// even though the declared kinds differ.
func TestCrossStateRemovalSeesTheSamePackageDatabase(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-b"))
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"alias": {Method: "aur", MethodKind: "aur", Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	other, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.RecordHostRoot(other); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state-a"))
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"primary": {Method: "native", MethodKind: "native", Config: map[string]any{"pkg": "shared"}},
	}}); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	sess := &removeSession{
		ctx:            context.Background(),
		state:          st,
		dryRun:         true,
		clan:           "arch",
		removedThisRun: map[string]bool{},
	}
	if sess.removeSingleTool("primary") {
		t.Fatal("native pacman removal succeeded while an AUR record tracks the package")
	}
	detail := sess.crossStateRemovalBlocker("primary", st.Tools["primary"])
	if detail == "" {
		t.Fatal("blocker did not report the AUR record")
	}
	if !strings.Contains(detail, "state-b") {
		t.Fatalf("blocker does not name the other state root: %s", detail)
	}
}
