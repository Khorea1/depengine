package exec

import (
	"context"
	"errors"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	depstate "github.com/Khorea1/depengine/internal/state"
)

func TestSatisfiedPreexistingToolHasNoManagedOwnership(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "npm", Config: map[string]any{"pkg": "demo"}}}}
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}
	ex := New()
	ex.schemaPath = "test-schema.toml"
	result := ToolResult{Tool: "demo", Status: StatusAlready, Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "demo"}}
	if err := ex.writeState(context.Background(), schema, &ExecReport{Tools: []ToolResult{result}}); err != nil {
		t.Fatal(err)
	}
	got, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Tools["demo"].ObservedOnly {
		t.Fatalf("preexisting package was silently adopted: %+v", got.Tools["demo"])
	}
	if len(got.OwnedResources) != 0 {
		t.Fatalf("observation claimed resources: %+v", got.OwnedResources)
	}
	if err := ex.writeState(context.Background(), schema, &ExecReport{Tools: []ToolResult{result}}); err != nil {
		t.Fatal(err)
	}
	got, err = depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Tools["demo"].ObservedOnly {
		t.Fatal("second observation changed provenance")
	}
}

func TestPreviouslyManagedSatisfiedToolRemainsManaged(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	initial := &depstate.State{Version: depstate.CurrentVersion, Tools: map[string]depstate.ToolState{"demo": {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "demo"}}}}
	if err := depstate.Save(initial); err != nil {
		t.Fatal(err)
	}
	ex := New()
	ex.schemaPath = "test-schema.toml"
	tool := &config.Tool{Name: "demo"}
	result := ToolResult{Tool: "demo", Status: StatusAlready, Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "demo"}}
	if err := ex.writeState(context.Background(), &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, &ExecReport{Tools: []ToolResult{result}}); err != nil {
		t.Fatal(err)
	}
	got, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Tools["demo"].ObservedOnly {
		t.Fatal("previous managed state was demoted")
	}
}

func TestObservedExternalToolCannotBeRepairedAfterAbsence(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	locked, err := depstate.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools["probe"] = depstate.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "probe"}}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	installs := 0
	npm := &testMockAdapter{kindValue: "npm", stateful: true, installFunc: func(string) error { installs++; return nil }}
	ex := preferenceGuardExecutor(npm)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(&config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}}), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("report = %+v, want blocked repair", report.Tools)
	}
	if installs != 0 {
		t.Fatalf("reinstalled an externally observed package %d times", installs)
	}
	stored, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Tools["probe"].ObservedOnly {
		t.Fatal("lost external provenance")
	}
	attempts := ex.ExplainToolWithTrackedState(context.Background(), preferenceGuardSchema(&config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}}).Tools["probe"], "linux", func() *depstate.ToolState { a := stored.Tools["probe"]; return &a }())
	if len(attempts) != 1 || attempts[0].ReasonCode != ReasonExternallyObserved {
		t.Fatalf("why predicted installation despite external origin: %+v", attempts)
	}
}

func TestObservedExternalStateRejectsImplicitInstallPromotion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	initial := &depstate.State{Version: depstate.CurrentVersion, Tools: map[string]depstate.ToolState{"demo": {Method: "npm", MethodKind: "npm", ObservedOnly: true}}}
	if err := depstate.Save(initial); err != nil {
		t.Fatal(err)
	}
	ex := New()
	ex.schemaPath = "test-schema.toml"
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": {Name: "demo"}}}
	result := ToolResult{Tool: "demo", Status: StatusInstalled, Method: "npm", MethodKind: "npm", InstallCommitted: true}
	if err := ex.writeState(context.Background(), schema, &ExecReport{Tools: []ToolResult{result}}); err == nil {
		t.Fatal("implicitly promoted observed-only to managed")
	}
	got, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Tools["demo"].ObservedOnly {
		t.Fatal("failed commit overwrote external provenance")
	}
}

func TestWhyIdentifiesSatisfiedExternalObservation(t *testing.T) {
	adapter := statefulMockAdapter("npm")
	adapter.installed = map[string]bool{"probe": true}
	ex := preferenceGuardExecutor(adapter)
	method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}}
	WithDefaultMethodOrder([]string{"npm"})(ex)
	tool := preferenceGuardSchema(method).Tools["probe"]
	tracked := &depstate.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true}
	attempts := ex.ExplainToolWithTrackedState(context.Background(), tool, "linux", tracked)
	if len(attempts) != 1 || attempts[0].Status != "already_installed" || attempts[0].ReasonCode != ReasonExternallyObserved {
		t.Fatalf("why lost external provenance: %+v", attempts)
	}
}

func TestNativeBatchSkipsPreexistingObservation(t *testing.T) {
	tool := batchProbeTool()
	adapter := &executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "native"}, presence: plan.PresenceAbsent}
	ex := batchProbeExecutor(adapter)
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}
	rc := batchProbeRunContext(ex, schema, &ExecReport{})
	rc.trackedTools = map[string]depstate.ToolState{"demo": {Method: "native", MethodKind: "native", ObservedOnly: true}}
	candidates, remaining, _ := ex.identifyBatchCandidates(context.Background(), rc, []string{"demo"})
	if len(candidates) != 0 || len(remaining) != 1 || remaining[0] != "demo" {
		t.Fatalf("batch could mutate observed-only package: candidates=%v remaining=%v", candidates, remaining)
	}
}

// Install treats a verification error on an externally observed tool as
// terminal (gateAlreadyInstalled), so why must not select a later fallback
// after it either.
func TestWhyBlocksFallbackAfterObservedVerificationError(t *testing.T) {
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{
		{Kind: "npm", Config: map[string]any{"pkg": "demo"}},
		{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
	}}
	npm := &executorAdapterV2Double{
		testMockAdapter: testMockAdapter{kindValue: "npm"},
		observeErr:      errors.New("probe unavailable"),
	}
	cargo := &executorAdapterV2Double{
		testMockAdapter: testMockAdapter{kindValue: "cargo"},
		presence:        plan.PresencePresent,
		observed:        plan.ObservedIdentity{Package: "demo"},
		knownFields:     []plan.IdentityField{plan.FieldPackage},
	}
	ex := New()
	WithAdapters(npm, cargo)(ex)
	WithDefaultMethodOrder([]string{"npm", "cargo"})(ex)
	tracked := &depstate.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true}
	attempts := ex.ExplainToolWithTrackedState(context.Background(), tool, "linux", tracked)
	if len(attempts) != 2 {
		t.Fatalf("attempts = %+v, want both candidates diagnosed", attempts)
	}
	if attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonExternallyObserved {
		t.Fatalf("attempts[0] = %+v, want externally_observed terminal failure", attempts[0])
	}
	if attempts[1].Status != "failed" || attempts[1].ReasonCode != ReasonBlockedByTerminal {
		t.Fatalf("attempts[1] = %+v, want blocked fallback, never already_installed", attempts[1])
	}
	if _, ok := FirstSelectableAttempt(attempts); ok {
		t.Fatalf("FirstSelectableAttempt selected a fallback after externally observed terminal failure: %+v", attempts)
	}
}
