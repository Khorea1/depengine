package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/state"
)

// Persist actual WAL transitions, not an invalid fixture rejected by Load.
func seedPendingTransaction(t *testing.T, kind string, ordinary bool) string {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	previous := state.ToolState{Method: "cargo", MethodKind: "cargo", Version: "1.0.0", OwnerSchemaPath: filepath.Join(t.TempDir(), "schema.toml"), Config: map[string]any{"pkg": "probe"}}
	initial := &state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{"probe": previous, "unrelated": {Method: "cargo", MethodKind: "cargo", Config: map[string]any{"pkg": "unrelated"}}}}
	if err := state.Save(initial); err != nil {
		t.Fatal(err)
	}
	snapshot, err := state.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	ls, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ls.Close() }()
	ls.State().Tools["other"] = state.ToolState{Method: "no-such-method", MethodKind: "no-such-method"}
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	ls.State().OwnedResources = []plan.OwnedResourceState{{Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"other"}}}
	if ordinary {
		ls.State().InstallAttempts = map[string]state.InstallAttempt{"other": {Method: "npm", MethodKind: "npm", StartedAt: "2026-11-29T00:00:00Z"}}
	}
	if kind == "preparation" {
		key := "candidate/v1/cHJvYmU/Y2FyZ28/" + strings.Repeat("0", 64)
		p := plan.PreparationPlan{Commit: []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}}
		if _, err := ls.BeginPreparation(key, p); err != nil {
			t.Fatal(err)
		}
		if _, err := ls.PlanPreparationCommit(key, p); err != nil {
			t.Fatal(err)
		}
	} else {
		resolved := plan.New("probe", "cargo", true)
		resolved.Identity.Version = "2.0.0"
		desired, err := plan.ProjectLock(resolved)
		if err != nil {
			t.Fatal(err)
		}
		candidate := state.ReplacementCandidate{Identity: desired.Candidate}
		if err := ls.BeginReplacement("probe", "cargo", candidate, candidate, previous, desired, "", nil); err != nil {
			t.Fatal(err)
		}
		if err := ls.PlanReplacementRemoval("probe"); err != nil {
			t.Fatal(err)
		}
	}
	return snapshot.Path
}

func TestPendingTransactionBlocksDestructiveCommands(t *testing.T) {
	for _, kind := range []string{"preparation", "replacement"} {
		for _, operation := range []string{"remove", "remove-other", "remove-all", "undo", "forget-target", "forget-other", "remove-dry-run", "undo-list"} {
			t.Run(kind+"/"+operation, func(t *testing.T) {
				snapshot := seedPendingTransaction(t, kind, false)
				before, err := state.Load()
				if err != nil {
					t.Fatal(err)
				}
				ctx := context.Background()
				adapter := &recordingRemoveAdapter{version: "1.0.0"}
				executor := exec.New()
				exec.WithAdapters(adapter)(executor)
				all, dryRun, force, jsonOut := operation == "remove-all", operation == "remove-dry-run", true, false
				schema, only := "", "probe"
				if all {
					only = ""
				} else if operation == "remove-other" {
					only = "unrelated"
				}
				switch operation {
				case "undo", "undo-list":
					list := operation == "undo-list"
					err = runUndo(ctx, &list, &snapshot, &jsonOut)
				case "forget-target":
					err = runForgetContext(ctx, "probe", false)
				case "forget-other":
					err = runForgetContext(ctx, "other", false)
				default:
					err = runRemoveWithExecutor(ctx, removeOptions{args: nil, all: &all, dryRun: &dryRun, schema: &schema, only: &only, force: &force, json: &jsonOut, executor: executor, facts: nil})
				}
				if dryRun || operation == "undo-list" {
					if err != nil {
						t.Fatalf("read-only operation blocked: %v", err)
					}
				} else if exitCodeOf(err) != 3 {
					t.Errorf("%s returned %v, want exit 3", operation, err)
				}
				if adapter.called {
					t.Error("removal invoked adapter despite pending transaction")
				}
				after, err := state.Load()
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatal("refusal or preview changed state")
				}
			})
		}
	}
}

func TestForgetAcknowledgesOrdinaryAttemptWithoutDroppingTransactionState(t *testing.T) {
	for _, kind := range []string{"preparation", "replacement"} {
		t.Run(kind, func(t *testing.T) {
			seedPendingTransaction(t, kind, true)
			before, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			out := captureStdout(t, func() {
				if err := runForgetContext(context.Background(), "other", true); err != nil {
					t.Fatalf("acknowledging ordinary attempt must not deadlock WAL recovery: %v", err)
				}
			})
			var report struct {
				Data struct {
					Tool        string `json:"tool"`
					AttemptOnly bool   `json:"attempt_only"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(out), &report); err != nil || report.Data.Tool != "other" || !report.Data.AttemptOnly {
				t.Fatalf("expected explicit attempt-only JSON result, got %s (error %v)", out, err)
			}
			if err := runForgetContext(context.Background(), "other", false); exitCodeOf(err) != 3 {
				t.Fatalf("second forget must preserve WAL recovery evidence, got %v", err)
			}
			after, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			before.InstallAttempts = nil
			before.Checksum = after.Checksum
			if !reflect.DeepEqual(before, after) {
				t.Fatal("acknowledgment changed transaction, tools, or resource ownership")
			}
		})
	}
}
