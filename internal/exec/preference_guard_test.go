package exec

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

// The recorded method is the installation's provenance, not a preference
// that can be silently rewritten when a different candidate becomes first.
func seedTrackedMethod(t *testing.T, name, kind, display string) {
	t.Helper()
	locked, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools[name] = state.ToolState{
		Method: display, MethodKind: kind,
		InstalledAt: "2026-11-22T00:00:00Z", RootRequested: true,
		Config: map[string]any{"pkg": name},
	}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
}

func preferenceGuardExecutor(adapters ...AdapterV2) *Executor {
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapters...)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo("/tmp/preference-guard-schema.toml", time.Time{})(ex)
	return ex
}

func preferenceGuardSchema(methods ...*config.MethodCandidate) *config.Schema {
	order := make([]string, 0, len(methods))
	for _, m := range methods {
		order = append(order, displayMethodKind(m))
	}
	return &config.Schema{
		Defaults: config.Defaults{MethodOrder: order},
		Tools:    map[string]*config.Tool{"probe": {Name: "probe", Methods: methods}},
	}
}

func TestPreferenceChangeCannotSilentlyCreateSecondManagerInstallation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedMethod(t, "probe", "cargo", "cargo")
	cargo := statefulMockAdapter("cargo")
	cargo.installed = map[string]bool{"probe": true}
	npmInstalls := 0
	npm := &testMockAdapter{kindValue: "npm", stateful: true, installFunc: func(string) error { npmInstalls++; return nil }}
	ex := preferenceGuardExecutor(npm, cargo)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(
		&config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}},
		&config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "probe"}},
	), "linux")
	if err != nil {
		t.Fatal(err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed || !strings.Contains(got.Error, "cargo") || !strings.Contains(got.Error, "npm") {
		t.Fatalf("unexpected result: %+v", got)
	}
	if npmInstalls != 0 {
		t.Fatalf("npm installs = %d, want none", npmInstalls)
	}
	persisted, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Tools["probe"].Method != "cargo" {
		t.Fatalf("lost tracked origin: %+v", persisted.Tools["probe"])
	}
}

func TestPreferenceGuardAllowsFallbackToTrackedMethodWhenPreferredUnavailable(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedMethod(t, "probe", "cargo", "cargo")
	cargo := statefulMockAdapter("cargo")
	cargo.installed = map[string]bool{"probe": true}
	npm := &testMockAdapter{kindValue: "npm", availableFunc: func() bool { return false }, installFunc: func(string) error { t.Fatal("npm must not install"); return nil }}
	ex := preferenceGuardExecutor(npm, cargo)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(
		&config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}},
		&config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "probe"}},
	), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Tools[0]; got.Status != StatusAlready || got.Method != "cargo" {
		t.Fatalf("existing method should be reused: %+v", got)
	}
}

func TestPreferenceGuardDistinguishesLabeledCandidatesWithinManager(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedMethod(t, "probe", "npm", "npm-old")
	npmInstalls := 0
	npm := &testMockAdapter{kindValue: "npm", installFunc: func(string) error { npmInstalls++; return nil }}
	ex := preferenceGuardExecutor(npm)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(
		&config.MethodCandidate{Kind: "npm", Label: "npm-new", Config: map[string]any{"pkg": "probe"}},
		&config.MethodCandidate{Kind: "npm", Label: "npm-old", Config: map[string]any{"pkg": "probe"}},
	), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Tools[0]; got.Status != StatusFailed || !strings.Contains(got.Error, "npm-old") {
		t.Fatalf("labeled candidate was allowed to switch: %+v", got)
	}
	if npmInstalls != 0 {
		t.Fatalf("npm installs = %d, want none", npmInstalls)
	}
}

func TestPreferenceGuardExcludesMismatchedToolFromNativeBatch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedMethod(t, "probe", "cargo", "cargo")
	native := &testMockAdapter{kindValue: "native", stateful: true}
	cargo := statefulMockAdapter("cargo")
	cargo.installed = map[string]bool{"probe": true}
	ex := preferenceGuardExecutor(native, cargo)
	WithFacts(&platform.Facts{OS: "linux", DistroID: "arch", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	s := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"native", "cargo"}}, Tools: map[string]*config.Tool{
		"probe": {Name: "probe", Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "probe"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "probe"}},
		}},
		"other": {Name: "other", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "other"}}}},
	}}
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]ToolResult)
	for _, r := range report.Tools {
		results[r.Tool] = r
	}
	if results["probe"].Status != StatusFailed || results["other"].Status != StatusInstalled {
		t.Fatalf("native batch bypassed conflict gate: %+v", results)
	}
	if native.Check(context.Background(), &run.FakeRunner{}, s.Tools["probe"], s.Tools["probe"].Methods[0]) {
		t.Fatal("native installed tracked Cargo tool via batch")
	}
	persisted, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Tools["probe"].Method != "cargo" {
		t.Fatalf("tracked method overwritten: %+v", persisted.Tools["probe"])
	}
}

func TestPreferenceGuardWhyDoesNotPredictBlockedInstallation(t *testing.T) {
	npm := &testMockAdapter{kindValue: "npm"}
	cargo := statefulMockAdapter("cargo")
	cargo.installed = map[string]bool{"probe": true}
	ex := preferenceGuardExecutor(npm, cargo)
	WithDefaultMethodOrder([]string{"npm", "cargo"})(ex)
	schema := preferenceGuardSchema(
		&config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe"}},
		&config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "probe"}},
	)
	tracked := &state.ToolState{Method: "cargo", MethodKind: "cargo"}
	attempts := ex.ExplainToolWithTrackedState(context.Background(), schema.Tools["probe"], "linux", tracked)
	if len(attempts) != 2 || attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonTrackedMethodConflict {
		t.Fatalf("why must explain the method mismatch, got %+v", attempts)
	}
	if attempts[1].Status != "failed" || attempts[1].ReasonCode != ReasonBlockedByTerminal {
		t.Fatalf("why cannot present the later tracked method as a selection: %+v", attempts)
	}
}
