package exec

// A before-install hook is arbitrary code, so its effects are unknown even
// when it succeeds. These regressions pin the durable boundary that stops a
// later attempt from silently re-running it, mirroring the ordinary installer
// entry boundary. No host package manager is invoked.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
)

func prehookFailureSchema() *config.Schema {
	return &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"github"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name:       "demo",
				PreInstall: []config.Hook{{Run: []string{"prehook"}}},
				Methods: []*config.MethodCandidate{
					{Kind: "github", Config: map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"}},
				},
			},
		},
	}
}

func TestPreinstallHookFailurePersistsUnresolvedAttempt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	runner := &run.FakeRunner{ExitCode: 1}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(&testMockAdapter{kindValue: "github", checkFunc: func(string) bool { return false }})(ex)
	WithAllowArbitraryCode()(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)

	report, err := ex.Execute(context.Background(), prehookFailureSchema(), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := report.Tools[0]; got.Status != StatusFailed {
		t.Fatalf("status = %v, want failed: %+v", got.Status, got)
	}

	persisted, err := depstate.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	attempt, ok := persisted.InstallAttempts["demo"]
	if !ok {
		t.Fatalf("a failed before-install hook left no durable boundary: %+v", persisted.InstallAttempts)
	}
	if attempt.Method != "github" || attempt.MethodKind != "github" || attempt.StartedAt == "" {
		t.Fatalf("attempt = %+v, want github/github with a start time", attempt)
	}
	if _, tracked := persisted.Tools["demo"]; tracked {
		t.Fatalf("failed install was tracked as success: %+v", persisted.Tools["demo"])
	}

	// A second run must refuse before executing the hook again.
	second := &run.FakeRunner{}
	ex2 := New()
	WithRunner(second)(ex2)
	WithAdapters(&testMockAdapter{kindValue: "github", checkFunc: func(string) bool { return false }})(ex2)
	WithAllowArbitraryCode()(ex2)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex2)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex2)
	_, err = ex2.Execute(context.Background(), prehookFailureSchema(), "linux")
	if err == nil || !strings.Contains(err.Error(), "unresolved install attempt") {
		t.Fatalf("second install error = %v, want the unresolved-attempt refusal", err)
	}
	for _, call := range second.Calls {
		if call.Name == "prehook" {
			t.Fatalf("the hole was re-run after a failed attempt: %#v", second.Calls)
		}
	}
}

// The hook writes the same marker the adapter would write later. Entering the
// adapter must not be rejected as a duplicate attempt, and its unknown outcome
// must leave exactly one durable boundary behind.
func TestPreinstallHookThenAdapterFailureKeepsAttempt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	installs := 0
	adapter := &testMockAdapter{kindValue: "github", installFunc: func(string) error {
		installs++
		return errors.New("installer failed after touching the host")
	}}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapter)(ex)
	WithAllowArbitraryCode()(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)

	report, err := ex.Execute(context.Background(), prehookFailureSchema(), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed || installs != 1 {
		t.Fatalf("result = %+v installs=%d, want a failed adapter attempt", got, installs)
	}
	if !strings.Contains(got.Error, "install outcome unknown") {
		t.Fatalf("error = %q, want the unknown-outcome diagnostic", got.Error)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := persisted.InstallAttempts["demo"]; !ok {
		t.Fatalf("adapter failure dropped the hook boundary: %+v", persisted.InstallAttempts)
	}
	if len(persisted.InstallAttempts) != 1 {
		t.Fatalf("attempts = %+v, want exactly one boundary", persisted.InstallAttempts)
	}
}

func TestPreinstallHookSuccessReleasesAttempt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(&testMockAdapter{kindValue: "github", stateful: true})(ex)
	WithAllowArbitraryCode()(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)

	report, err := ex.Execute(context.Background(), prehookFailureSchema(), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := report.Tools[0]; got.Status != StatusInstalled {
		t.Fatalf("status = %v, want installed: %+v", got.Status, got)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if len(persisted.InstallAttempts) != 0 {
		t.Fatalf("committed install kept the hook boundary: %+v", persisted.InstallAttempts)
	}
	if _, tracked := persisted.Tools["demo"]; !tracked {
		t.Fatalf("committed install was not tracked: %+v", persisted.Tools)
	}
}

// The upgrade command reaches the replacement path, not the ordinary install
// loop. An unresolved installer entry must block that path too, or `audit`
// would say "do not retry" while `upgrade` mutated the host anyway.
func TestResolvedUpgradeRefusesUnresolvedInstallAttempt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	locked, err := depstate.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools["demo"] = depstate.ToolState{
		Method: "npm", MethodKind: "npm", Version: "1.0.0", RootRequested: true,
		Config: map[string]any{"pkg": "demo", "version": "1.0.0"},
	}
	if locked.State().InstallAttempts == nil {
		locked.State().InstallAttempts = map[string]depstate.InstallAttempt{}
	}
	locked.State().InstallAttempts["demo"] = depstate.InstallAttempt{
		Method: "npm", MethodKind: "npm", StartedAt: "2026-11-26T00:00:00Z",
	}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}

	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{
		{Kind: "npm", Config: map[string]any{"pkg": "demo", "version": "2.0.0"}},
	}}
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}
	resolved := plan.New("demo", "npm", true)
	resolved.Identity.Package = "demo"
	resolved.Identity.Version = "2.0.0"
	adapter := &testMockAdapter{kindValue: "npm"}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)
	previous := locked.State().Tools["demo"]

	_, err = ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], &resolved, previous)
	if err == nil || !strings.Contains(err.Error(), "unresolved install attempt") {
		t.Fatalf("upgrade error = %v, want the unresolved-attempt refusal", err)
	}
	persisted, loadErr := depstate.Load()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if got := persisted.Tools["demo"].Version; got != "1.0.0" {
		t.Fatalf("tracked version = %q, want the untouched 1.0.0", got)
	}
	if _, pending := persisted.InstallAttempts["demo"]; !pending {
		t.Fatal("refused upgrade dropped the unresolved attempt without an explicit forget")
	}
}

func TestPrerequisiteFailureAfterPrehookDoesNotTryAnotherMethod(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	runner := &run.FakeRunner{}
	github := &testMockAdapter{
		kindValue: "github",
		checkFunc: func(string) bool { return false },
		installFunc: func(name string) error {
			if name == "helper" {
				return errors.New("helper install failed after touching the host")
			}
			return nil
		},
	}
	pipxInstalls := 0
	pipx := statefulMockAdapter("pipx")
	pipx.installFunc = func(string) error { pipxInstalls++; return nil }
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(github, pipx)(ex)
	WithAllowArbitraryCode()(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)

	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"github", "pipx"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name:       "demo",
				PreInstall: []config.Hook{{Run: []string{"prehook"}}},
				Methods: []*config.MethodCandidate{
					{
						Kind:     "github",
						Config:   map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"},
						Requires: []string{"helper"},
					},
					{Kind: "pipx", Config: map[string]any{"pkg": "demo"}},
				},
			},
			"helper": {
				Name:    "helper",
				Methods: []*config.MethodCandidate{{Kind: "github", Config: map[string]any{"repo": "owner/helper", "asset": "helper.tar.gz"}}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var demo *ToolResult
	for i := range report.Tools {
		if report.Tools[i].Tool == "demo" {
			demo = &report.Tools[i]
		}
	}
	if demo == nil || demo.Status != StatusFailed {
		t.Fatalf("demo result = %+v, want terminal failure", demo)
	}
	if len(demo.Methods) != 1 || demo.Methods[0].Kind != "github" {
		t.Fatalf("demo attempts = %+v, want only the github candidate", demo.Methods)
	}
	prehooks := 0
	for _, call := range runner.Calls {
		if call.Name == "prehook" {
			prehooks++
		}
	}
	if prehooks != 1 {
		t.Fatalf("before-install hook calls = %d, want exactly one: %#v", prehooks, runner.Calls)
	}
	if pipxInstalls != 0 {
		t.Fatalf("pipx installs = %d, want no fallback after the hook ran", pipxInstalls)
	}
}

// Dry-run and a hook whose when condition does not match must not write a
// durable boundary: neither crosses a mutation boundary.
func TestPreinstallBoundaryOnlyWhenTheHookCanRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dryRun bool
		when   *config.Condition
	}{
		{name: "dry run", dryRun: true},
		{name: "when does not match", when: &config.Condition{OS: []string{"plan9"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			schema := prehookFailureSchema()
			schema.Tools["demo"].PreInstall = []config.Hook{{Run: []string{"prehook"}, When: tc.when}}
			ex := New()
			WithRunner(&run.FakeRunner{})(ex)
			WithAdapters(&testMockAdapter{kindValue: "github", stateful: true})(ex)
			WithAllowArbitraryCode()(ex)
			WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
			WithSchemaInfo(filepath.Join(t.TempDir(), "schema.toml"), time.Now())(ex)
			if tc.dryRun {
				WithDryRun()(ex)
			}
			if _, err := ex.Execute(context.Background(), schema, "linux"); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			persisted, err := depstate.Load()
			if err != nil {
				t.Fatal(err)
			}
			if len(persisted.InstallAttempts) != 0 {
				t.Fatalf("installer boundary written without running the hook: %+v", persisted.InstallAttempts)
			}
		})
	}
}
