package app

import (
	"context"
	"reflect"
	"testing"

	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/state"
)

func TestPendingInstallBlocksRemoveAndUndo(t *testing.T) {
	for _, operation := range []string{"remove", "remove-all", "undo", "remove-dry-run"} {
		t.Run(operation, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			ctx := context.Background()
			initial := &state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{}}
			if err := state.Save(initial); err != nil {
				t.Fatal(err)
			}
			snapshot, err := state.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			// The pending installer may affect resources outside its logical
			// tool. Even removal of a different tracked tool must stop.
			tracked := state.ToolState{Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}}
			if operation == "undo" {
				// No real adapter may run even if the regression reappears.
				tracked.Method, tracked.MethodKind = "no-such-method", "no-such-method"
			}
			initial.Tools["other"] = tracked
			initial.InstallAttempts = map[string]state.InstallAttempt{
				"probe": {Method: "npm", MethodKind: "npm", StartedAt: "2026-11-29T00:00:00Z"},
			}
			if err := state.Save(initial); err != nil {
				t.Fatal(err)
			}
			before, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			adapter := &recordingRemoveAdapter{}
			executor := exec.New()
			exec.WithAdapters(adapter)(executor)
			all, dryRun, force, jsonOut := operation == "remove-all", operation == "remove-dry-run", true, false
			schema, only := "", "other"
			if all {
				only = ""
			}
			if operation == "undo" {
				list := false
				err = runUndo(ctx, &list, &snapshot.Path, &jsonOut)
			} else {
				err = runRemoveWithExecutor(ctx, removeOptions{args: nil, all: &all, dryRun: &dryRun, schema: &schema, only: &only, force: &force, json: &jsonOut, executor: executor, facts: nil})
			}
			if dryRun {
				if err != nil {
					t.Fatalf("read-only preview blocked: %v", err)
				}
			} else if exitCodeOf(err) != 3 {
				t.Fatalf("%s returned %v, want exit 3", operation, err)
			}
			if adapter.called {
				t.Fatal("removal invoked adapter despite unresolved attempt")
			}
			after, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("pending-attempt refusal or preview changed state")
			}
		})
	}
}
