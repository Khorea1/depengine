package exec

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

func TestFailedPreparationCommitDoesNotCompensateIndeterminatePublication(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantLeave bool
	}{
		{"indeterminate", state.ErrPublicationIndeterminate, true},
		{"before publication", errors.New("write failed"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, rolledBack := false, false
			err := resolveFailedPreparationCommit(tc.err, func() error { left = true; return nil }, func() error { rolledBack = true; return nil })
			if err != nil || left != tc.wantLeave || rolledBack == tc.wantLeave {
				t.Fatalf("leave=%v rollback=%v err=%v", left, rolledBack, err)
			}
		})
	}
}

func TestFailedPreparationCommitPreservesPriorEffects(t *testing.T) {
	for _, tc := range []struct {
		name     string
		hook     bool
		requires []string
	}{
		{name: "before hook", hook: true},
		{name: "method prerequisite", requires: []string{"helper"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			ctx := context.Background()
			schema := sourceBackedSchema()
			tool := schema.Tools["demo"]
			method := tool.Methods[0]
			method.Requires = tc.requires
			ex := New()
			WithRunner(&run.FakeRunner{})(ex)
			WithSchemaInfo("schema.toml", time.Now())(ex)
			locked, err := state.LoadLocked()
			if err != nil {
				t.Fatal(err)
			}
			tx := &sourcePreparationTransaction{locked: locked, key: "owner"}
			defer func() { _ = tx.close() }()
			if _, err := locked.BeginPreparation(tx.key, tx.plan); err != nil {
				t.Fatal(err)
			}
			if tc.hook {
				if err := persistInstallAttempts(locked, installEntry{tool: tool.Name, method: "cargo", kind: "cargo"}); err != nil {
					t.Fatal(err)
				}
			}
			ac := &candidateAttempt{
				tool: tool, method: method, displayKind: "cargo", toolCtx: ctx,
				run: ex.newRunContext(ctx, schema, ""), prepared: candidateSourcePreparation{tx: tx},
				hookAttemptPersisted: tc.hook, preHookRan: tc.hook,
				resources: []plan.ResourceUse{{}},
			}
			result := ToolResult{Tool: tool.Name}
			ex.installCandidate(ac, &result)
			if result.Status != StatusFailed || !result.fallbackStopped || !tx.closed {
				t.Fatalf("expected blocked failure and released lock: %+v", result)
			}
			st, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := st.PreparationJournals["owner"]; !ok {
				t.Fatal("preparation journal was rolled back after prior effects")
			}
			if tc.hook && st.InstallAttempts[tool.Name].Method != "cargo" {
				t.Fatal("before-hook attempt was lost")
			}
		})
	}
}

func TestReplacementIndeterminateCommitDoesNotRestoreQuarantine(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const name = "demo"
	previous := state.ToolState{Method: "npm", MethodKind: "npm", Version: "1.0.0", RootRequested: true, Config: map[string]any{"pkg": "package-demo", "version": "1.0.0"}}
	locked, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools[name] = previous
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	adapter := &quarantiningAdapter{
		replacementRecoveryAdapter: &replacementRecoveryAdapter{
			executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "npm"}},
			installed:               map[string]string{name: "1.0.0"},
		},
		previousVersion: "1.0.0",
	}
	method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "package-demo", "version": "2.0.0"}}
	tool := &config.Tool{Name: name, Methods: []*config.MethodCandidate{method}}
	schema := &config.Schema{Tools: map[string]*config.Tool{name: tool}}
	resolved := plan.New(name, "npm", true)
	resolved.Identity.Package = "package-demo"
	resolved.Identity.Version = "2.0.0"
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapter)(ex)
	WithSchemaInfo("schema.yaml", time.Time{})(ex)
	ex.afterReplacementCommit = func(err error) error {
		if err != nil {
			return err
		}
		return state.ErrPublicationIndeterminate
	}
	result, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "", tool, method, &resolved, previous)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusFailed {
		t.Fatalf("status = %v: %+v", result.Status, result)
	}
	if !adapter.quarantined || adapter.rolledBack || adapter.committed {
		t.Fatalf("quarantine=%v rollback=%v commit=%v", adapter.quarantined, adapter.rolledBack, adapter.committed)
	}
	if got := adapter.installed[name]; got != "2.0.0" {
		t.Fatalf("installed version = %q", got)
	}
}

func TestFailedPreparedFinalizationCannotCommitThroughReport(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	schema := sourceBackedSchema()
	tool := schema.Tools["demo"]
	method := tool.Methods[0]
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(&testMockAdapter{kindValue: "cargo"})(ex)
	WithSchemaInfo("schema.toml", time.Now())(ex)
	locked, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	tx := &sourcePreparationTransaction{locked: locked, key: "owner"}
	defer func() { _ = tx.close() }()
	if _, err := locked.BeginPreparation(tx.key, tx.plan); err != nil {
		t.Fatal(err)
	}
	ac := &candidateAttempt{
		tool: tool, method: method, displayKind: "cargo", toolCtx: ctx,
		prepared: candidateSourcePreparation{tx: tx},
	}
	if err := ac.planInstallCommit(); err != nil {
		t.Fatal(err)
	}
	// Simulate a stale finalizer. The durable journal is still valid.
	tx.key = "stale"
	result := ToolResult{Tool: tool.Name}
	ex.finishInstalled(ac, &result)
	if result.Status != StatusFailed || !tx.closed {
		t.Fatalf("expected failed finalization and released state lock: %+v", result)
	}
	if err := ex.writeState(ctx, schema, &ExecReport{Tools: []ToolResult{result}}); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, tracked := st.Tools[tool.Name]; tracked || st.InstallAttempts[tool.Name].Method != "cargo" || st.PreparationJournals["owner"].Status != plan.PreparationCommitting {
		t.Fatalf("report bypassed failed finalization: %+v", st)
	}
}
