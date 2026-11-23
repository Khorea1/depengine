package exec

import (
	"context"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func toolVersionSchema() *config.Schema {
	return &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"native", "npm"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo", Version: "1.2.3", MethodOnly: []string{"native", "npm"},
				Methods: []*config.MethodCandidate{
					{Kind: "native", Config: map[string]any{"pkg": "demo"}},
					{Kind: "npm", Config: map[string]any{"pkg": "demo"}},
				},
			},
		},
	}
}

func TestToolVersionSkipsUnversionedNativeAndProjectsExactVersionToFallback(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	schema := toolVersionSchema()
	unwantedNativeCalls := 0
	native := &testMockAdapter{kindValue: "native", installFunc: func(string) error { unwantedNativeCalls++; return nil }}
	npm := &executorAdapterV2Double{
		testMockAdapter: testMockAdapter{kindValue: "npm"},
		presence:        plan.PresenceAbsent,
		postInstall: &plan.Observation{
			Presence:    plan.PresencePresent,
			Identity:    plan.ObservedIdentity{Package: "demo", Version: "1.2.3"},
			KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
		},
	}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(native, npm)(ex)
	WithDefaultMethodOrder([]string{"native", "npm"})(ex)

	attempts := ex.ExplainTool(context.Background(), schema.Tools["demo"], "")
	if len(attempts) != 2 || attempts[0].Status != "skip_capability" || attempts[1].Status != "would_install" {
		t.Fatalf("why attempts=%+v", attempts)
	}
	if !strings.Contains(attempts[0].Error, "exact-version") {
		t.Fatalf("native reason=%q", attempts[0].Error)
	}
	if attempts[1].Candidate != 1 || !attempts[1].CandidateKnown {
		t.Fatalf("candidate identity lost: %+v", attempts[1])
	}
	if attempts[1].PlanIntent == nil || attempts[1].PlanIntent.Identity.Version != "1.2.3" {
		t.Fatalf("fallback intent lacks required version: %+v", attempts[1].PlanIntent)
	}

	report, err := ex.Execute(context.Background(), schema, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusInstalled || report.Tools[0].Method != "npm" {
		t.Fatalf("install report=%+v", report.Tools)
	}
	if unwantedNativeCalls != 0 || npm.installCall != 1 || npm.installed == nil || npm.installed.Identity.Version != "1.2.3" {
		t.Fatalf("native calls=%d, npm installs=%d, npm plan=%+v", unwantedNativeCalls, npm.installCall, npm.installed)
	}
	for _, method := range schema.Tools["demo"].Methods {
		if _, found := method.Config["version"]; found {
			t.Fatalf("execution mutated declared schema: %+v", method)
		}
	}
}

func TestToolVersionUnprojectedOrUnsupportedMethodCannotBypassPlanGate(t *testing.T) {
	tool := &config.Tool{Name: "demo", Version: "1.2.3"}
	for _, method := range []*config.MethodCandidate{
		{Kind: "native", Config: map[string]any{"pkg": "demo"}},
		{Kind: "npm", Config: map[string]any{"pkg": "demo", "version": "9.9.9"}},
		{Kind: "cargo", Config: map[string]any{"pkg": "demo", "git": "https://example.test/demo.git"}},
		{Kind: "http", Config: map[string]any{"url": "https://example.test/demo.tar.gz"}},
	} {
		_, err := CandidatePlanIntent(tool, method)
		if !plan.IsClass(err, plan.ErrorUnsupportedCapability) {
			t.Errorf("method %s got error %v, want unsupported capability", method.Kind, err)
		}
	}
}

// Native methods rejected by the tool-wide exact-version capability gate
// must not trigger a host package-index update or an elevation request.
func TestToolVersionSkipsNativeHousekeepingBeforeMutation(t *testing.T) {
	schema := toolVersionSchema()
	ex := New()
	WithFacts(&platform.Facts{OS: "linux", DistroID: "debian", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithDefaultMethodOrder(schema.Defaults.MethodOrder)(ex)
	rc := ex.newRunContext(context.Background(), schema, "debian")
	if ex.hasApplicableNativeMethod(rc) {
		t.Fatal("native exact-version-ineligible method should not trigger apt-get update")
	}
	if ex.needsElevation(rc) {
		t.Fatal("native exact-version-ineligible method should not prompt for elevation")
	}
	schema.Tools["demo"].Version = ""
	rc = ex.newRunContext(context.Background(), schema, "debian")
	if !ex.hasApplicableNativeMethod(rc) {
		t.Fatal("unversioned native candidate should still be detected")
	}
}
