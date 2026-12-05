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
