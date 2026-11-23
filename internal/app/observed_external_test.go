package app

import (
	"context"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

func TestPreexistingToolCannotBeRemovedOrDryRunPlanned(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	observed := state.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "demo"}}
	for _, dry := range []bool{true, false} {
		sess := &removeSession{ctx: context.Background(), state: &state.State{Tools: map[string]state.ToolState{"demo": observed}}, dryRun: dry}
		if sess.removeSingleTool("demo") {
			t.Fatalf("remove accepted external observation (dryRun=%v)", dry)
		}
		if _, ok := sess.state.Tools["demo"]; !ok {
			t.Fatal("remove discarded observed state")
		}
	}
}

func TestPreexistingToolIsReportedSeparatelyFromManaged(t *testing.T) {
	rows := classifyStatusTools(map[string]state.ToolState{"demo": {Method: "npm", ObservedOnly: true}}, nil, nil, false)
	if len(rows) != 1 || rows[0].Status != "observed" {
		t.Fatalf("status rows = %+v; want observed", rows)
	}
}

func TestUpgradeDiscoveryRefusesExternallyObservedTool(t *testing.T) {
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "npm", Config: map[string]any{"pkg": "demo"}}}}
	st := &state.State{Tools: map[string]state.ToolState{"demo": {Method: "npm", MethodKind: "npm", ObservedOnly: true}}}
	_, failures := collectOutdatedTools(context.Background(), st, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, nil, "demo", nil, "")
	if len(failures) != 1 || failures[0].Status != "failed" {
		t.Fatalf("upgrade discovery did not refuse external tool: %+v", failures)
	}
}

func TestObservedStatusPreservesExternalProvenanceAfterVerification(t *testing.T) {
	observation := plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo"}, KnownFields: []plan.IdentityField{plan.FieldPackage}}
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/demo"}}}}
	adapter := &phaseTestAdapter{available: true, observation: &observation}
	ex := exec.New()
	exec.WithAdapters(adapter)(ex)
	exec.WithRunner(&run.FakeRunner{})(ex)
	installed := map[string]state.ToolState{"demo": {Method: "go", MethodKind: "go", ObservedOnly: true, Config: map[string]any{"pkg": "example.test/demo"}}}
	rows := classifyStatusTools(installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, nil, false)
	got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, nil, ex, "unknown")
	if len(got) != 1 || got[0].Status != "observed" || !got[0].ObservedOnly {
		t.Fatalf("observation became managed after verification: %+v", got)
	}
}

func TestUndoCannotRemoveExternalObservation(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{"demo": {Method: "npm", MethodKind: "npm", ObservedOnly: true}}}
	original, removed, failed := removeUndoTools(context.Background(), []string{"demo"}, st, exec.New(), "linux")
	if !failed || removed["demo"] || !original["demo"].ObservedOnly || !st.Tools["demo"].ObservedOnly {
		t.Fatalf("undo removed observed external tool: original=%+v removed=%+v failed=%v", original, removed, failed)
	}
}
