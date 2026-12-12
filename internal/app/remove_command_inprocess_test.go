package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/state"
)

func TestRemoveLoadsExplicitManifest(t *testing.T) {
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.toml")
	manifest := filepath.Join(dir, "manifest.toml")
	if err := os.WriteFile(schema, []byte("schema_version = 1\n[tools]\ntool = {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte("schema_version = 1\n[packages.tool.github-release]\nkind = 'github'\nrepo = 'example/tool'\nasset = 'tool.zip'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tools, _, err := loadRemoveSchemaTools(schema, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := findStateMethodCandidate(tools["tool"], state.ToolState{Method: "github-release", MethodKind: "github"}); err != nil {
		t.Fatalf("manifest candidate unavailable for removal: %v", err)
	}
}

// TestRunRemoveInvokesAdapterRemover exercises the command orchestration in
// process: state load, target selection, adapter lookup, Remove, and state
// persistence. The adapter is deliberately inert, so no host package manager
// or child depengine process is involved.
func TestRunRemoveInvokesAdapterRemover(t *testing.T) {
	adapter := &recordingRemoveAdapter{}
	executor := exec.New()
	exec.WithAdapters(adapter)(executor)

	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	writeTestState(t, stateHome, map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
	})

	all, dryRun, force := false, false, false
	schema, only := "", "tool"
	if err := runRemoveWithExecutor(context.Background(), removeOptions{args: nil, all: &all, dryRun: &dryRun, schema: &schema, only: &only, force: &force, json: new(bool), executor: executor, facts: nil}); err != nil {
		t.Fatalf("runRemove: %v", err)
	}
	if !adapter.called {
		t.Fatal("runRemove did not invoke Adapter.Remove")
	}
	if adapter.gotTool == nil || adapter.gotTool.Name != "tool" {
		t.Fatalf("Remove tool = %#v, want tool", adapter.gotTool)
	}
	if adapter.gotMethod == nil || adapter.gotMethod.Config["pkg"] != "example/tool" {
		t.Fatalf("Remove method = %#v, want persisted method config", adapter.gotMethod)
	}
	if _, ok := loadTestState(t, stateHome).Tools["tool"]; ok {
		t.Fatal("successful removal remained in persisted state")
	}
}

func TestRunRemoveAdapterFailureRetainsState(t *testing.T) {
	adapter := &recordingRemoveAdapter{err: errors.New("remove failed")}
	executor := exec.New()
	exec.WithAdapters(adapter)(executor)

	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	writeTestState(t, stateHome, map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
	})

	all, dryRun, force := false, false, false
	schema, only := "", "tool"
	if code := requireExitCode(t, runRemoveWithExecutor(context.Background(), removeOptions{args: nil, all: &all, dryRun: &dryRun, schema: &schema, only: &only, force: &force, json: new(bool), executor: executor, facts: nil})); code != 1 {
		t.Fatalf("runRemove exit code = %d, want 1", code)
	}
	if !adapter.called {
		t.Fatal("runRemove did not invoke Adapter.Remove")
	}
	if _, ok := loadTestState(t, stateHome).Tools["tool"]; !ok {
		t.Fatal("failed removal must retain persisted state")
	}
}

func TestRunRemoveDryRunDoesNotInvokeAdapterRemover(t *testing.T) {
	adapter := &recordingRemoveAdapter{}
	executor := exec.New()
	exec.WithAdapters(adapter)(executor)

	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	writeTestState(t, stateHome, map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
	})

	all, dryRun, force := false, true, false
	schema, only := "", "tool"
	if err := runRemoveWithExecutor(context.Background(), removeOptions{args: nil, all: &all, dryRun: &dryRun, schema: &schema, only: &only, force: &force, json: new(bool), executor: executor, facts: nil}); err != nil {
		t.Fatalf("runRemove dry-run: %v", err)
	}
	if adapter.called {
		t.Fatal("dry-run invoked Adapter.Remove")
	}
	if _, ok := loadTestState(t, stateHome).Tools["tool"]; !ok {
		t.Fatal("dry-run changed persisted state")
	}
}

func TestRunRemoveRefusesLegacyTargets(t *testing.T) {
	for _, mode := range []string{"explicit", "only", "all"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_STATE_HOME", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			writeTestState(t, home, map[string]state.ToolState{
				"tool": {Method: "cargo", MethodKind: "cargo", Config: map[string]any{"pkg": "example/tool"}},
			})
			adapter := &recordingRemoveAdapter{}
			executor := exec.New()
			exec.WithAdapters(adapter)(executor)
			all, dry, force := mode == "all", false, true
			schema, only := "", ""
			var args []string
			switch mode {
			case "explicit":
				args = []string{"tool"}
			case "only":
				only = "tool"
			}
			err := runRemoveWithExecutor(context.Background(), removeOptions{args: args, all: &all, dryRun: &dry, schema: &schema, only: &only, force: &force, json: new(bool), executor: executor, facts: nil})
			if requireExitCode(t, err) != 1 || adapter.called {
				t.Fatalf("legacy removal was not refused: %v", err)
			}
			if _, ok := loadTestState(t, home).Tools["tool"]; !ok {
				t.Fatal("refused removal discarded tracking")
			}
		})
	}
}

func TestRemoveAndUndoRefuseCorruptHostRegistry(t *testing.T) {
	for _, mode := range []string{"explicit", "only", "all", "dry-run", "undo"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_STATE_HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
			t.Setenv("APPDATA", filepath.Join(home, "config"))
			t.Setenv("LOCALAPPDATA", filepath.Join(home, "cache"))
			writeTestState(t, home, map[string]state.ToolState{
				"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
			})
			configDir, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			registry := filepath.Join(configDir, "depengine", "host-roots.json")
			if err := os.MkdirAll(filepath.Dir(registry), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(registry, []byte("not json"), 0o600); err != nil {
				t.Fatal(err)
			}
			adapter := &recordingRemoveAdapter{}
			executor := exec.New()
			exec.WithAdapters(adapter)(executor)
			if mode == "undo" {
				st := loadTestState(t, home)
				_, succeeded, failed := removeUndoTools(context.Background(), []string{"tool"}, &st, executor, "")
				if !failed || succeeded["tool"] || adapter.called {
					t.Fatal("undo proceeded despite corrupt registry")
				}
			} else {
				all, dry, force := mode == "all", mode == "dry-run", true
				schema, only := "", ""
				var args []string
				if mode == "only" {
					only = "tool"
				} else if !all {
					args = []string{"tool"}
				}
				err := runRemoveWithExecutor(context.Background(), removeOptions{args: args, all: &all, dryRun: &dry, schema: &schema, only: &only, force: &force, json: new(bool), executor: executor, facts: nil})
				if requireExitCode(t, err) != 1 || adapter.called {
					t.Fatalf("remove proceeded despite corrupt registry: %v", err)
				}
			}
			if _, ok := loadTestState(t, home).Tools["tool"]; !ok {
				t.Fatal("refusal discarded tracking")
			}
		})
	}
}
