package exec

// A before-upgrade hook is arbitrary code too. The upgrade command reaches the
// replacement API rather than the ordinary install loop, so its hook boundary
// must be adopted and released by the replacement WAL: a marker left after WAL
// creation would block the recovery that resolves that tool.

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
)

const upgradeHookTool = "demo"

func seedTrackedUpgrade(t *testing.T, version string) depstate.ToolState {
	t.Helper()
	locked, err := depstate.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	previous := depstate.ToolState{
		Method: "npm", MethodKind: "npm", Version: version, RootRequested: true,
		Config: map[string]any{"pkg": upgradeHookTool, "version": version},
	}
	locked.State().Tools[upgradeHookTool] = previous
	if err := locked.Save(); err != nil {
		_ = locked.Close()
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	return previous
}

func upgradeToolAndPlan(t *testing.T, withBeforeHook bool) (*config.Tool, *plan.ResolvedInstallPlan) {
	t.Helper()
	method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": upgradeHookTool, "version": "2.0.0"}}
	tool := &config.Tool{Name: upgradeHookTool, Methods: []*config.MethodCandidate{method}}
	resolved := plan.New(upgradeHookTool, "npm", true)
	resolved.Identity.Package = upgradeHookTool
	resolved.Identity.Version = "2.0.0"
	if withBeforeHook {
		resolved.Hooks = []plan.LifecycleHook{{
			ID: "before-upgrade", Transition: plan.TransitionUpgrade, Timing: plan.HookBefore,
			Operation:     plan.Operation{Kind: "hook", Effect: plan.EffectMutation, Command: []string{"prehook"}, ArbitraryCode: true},
			FailurePolicy: plan.HookFailAbort,
		}}
	}
	return tool, &resolved
}

func newUpgradeHookExecutor(t *testing.T, runner run.Runner, adapter AdapterV2) *Executor {
	t.Helper()
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	WithAllowArbitraryCode()(ex)
	WithOutput(io.Discard)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithSchemaInfo("schema.yaml", time.Time{})(ex)
	return ex
}

func TestUpgradeBeforeHookFailurePersistsAttemptAndKeepsOldVersion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	previous := seedTrackedUpgrade(t, "1.0.0")
	tool, resolved := upgradeToolAndPlan(t, true)
	schema := &config.Schema{Tools: map[string]*config.Tool{upgradeHookTool: tool}}
	adapter := &replacementRecoveryAdapter{
		executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "npm"}},
		installed:               map[string]string{upgradeHookTool: "1.0.0"},
	}
	runner := &run.FakeRunner{ExitCode: 1}
	ex := newUpgradeHookExecutor(t, runner, adapter)

	result, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], resolved, previous)
	if err != nil {
		t.Fatalf("ExecuteResolvedUpgradeCandidate: %v", err)
	}
	if result.Status != StatusFailed {
		t.Fatalf("status = %v, want failed: %+v", result.Status, result)
	}
	if len(adapter.removed) != 0 || len(adapter.order) != 0 {
		t.Fatalf("replacement mutated the host after a failed hook: removed=%v installed=%v", adapter.removed, adapter.order)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted.Tools[upgradeHookTool].Version; got != "1.0.0" {
		t.Fatalf("tracked version = %q, want untouched 1.0.0", got)
	}
	attempt, ok := persisted.InstallAttempts[upgradeHookTool]
	if !ok || attempt.Method != "npm" || attempt.MethodKind != "npm" {
		t.Fatalf("failed before-upgrade hook left no durable boundary: %+v", persisted.InstallAttempts)
	}

	second := &run.FakeRunner{}
	ex2 := newUpgradeHookExecutor(t, second, adapter)
	if _, err := ex2.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], resolved, previous); err == nil ||
		!strings.Contains(err.Error(), "unresolved install attempt") {
		t.Fatalf("second upgrade error = %v, want the unresolved-attempt refusal", err)
	}
	for _, call := range second.Calls {
		if call.Name == "prehook" {
			t.Fatalf("the before-upgrade hook was re-run after a failed attempt: %#v", second.Calls)
		}
	}
}

func TestUpgradeBeforeHookMarkerIsAdoptedByReplacementWAL(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	previous := seedTrackedUpgrade(t, "1.0.0")
	tool, resolved := upgradeToolAndPlan(t, true)
	schema := &config.Schema{Tools: map[string]*config.Tool{upgradeHookTool: tool}}
	adapter := &replacementRecoveryAdapter{
		executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "npm"}},
		installed:               map[string]string{upgradeHookTool: "1.0.0"},
	}
	ex := newUpgradeHookExecutor(t, &run.FakeRunner{}, adapter)
	checked := false
	ex.beforeReplacementSave = func(boundary string) {
		if boundary != "removal_boundary" {
			return
		}
		checked = true
		data, readErr := os.ReadFile(depstate.DefaultPath())
		if readErr != nil {
			t.Fatalf("read durable state inside replacement: %v", readErr)
		}
		var durable depstate.State
		if err := json.Unmarshal(data, &durable); err != nil {
			t.Fatalf("decode durable state: %v", err)
		}
		if _, exists := durable.InstallAttempts[upgradeHookTool]; exists {
			t.Fatalf("hook marker survived WAL creation and would block its own recovery: %+v", durable.InstallAttempts)
		}
		if _, exists := durable.ReplacementTransactions[upgradeHookTool]; !exists {
			t.Fatal("replacement WAL was not durable when the hook marker was released")
		}
	}

	result, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], resolved, previous)
	if err != nil {
		t.Fatalf("ExecuteResolvedUpgradeCandidate: %v", err)
	}
	if !checked {
		t.Fatal("replacement never reached its removal boundary")
	}
	if result.Status != StatusInstalled {
		t.Fatalf("status = %v, want installed: %+v", result.Status, result)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted.Tools[upgradeHookTool].Version; got != "2.0.0" {
		t.Fatalf("tracked version = %q, want 2.0.0", got)
	}
	if len(persisted.InstallAttempts) != 0 {
		t.Fatalf("committed upgrade kept an install attempt: %+v", persisted.InstallAttempts)
	}
	if len(persisted.ReplacementTransactions) != 0 {
		t.Fatalf("committed upgrade kept a replacement WAL: %+v", persisted.ReplacementTransactions)
	}
}

func TestUpgradeBeforeHookMarkerSurvivesFailedWALBegin(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	previous := seedTrackedUpgrade(t, "1.0.0")
	tool, resolved := upgradeToolAndPlan(t, true)
	schema := &config.Schema{Tools: map[string]*config.Tool{upgradeHookTool: tool}}
	adapter := &replacementRecoveryAdapter{
		executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "npm"}},
		installed:               map[string]string{upgradeHookTool: "1.0.0"},
	}
	ex := newUpgradeHookExecutor(t, &run.FakeRunner{}, adapter)

	statePath := depstate.DefaultPath()
	blockedPath := statePath + ".blocked"
	blocked := false
	ex.beforeReplacementSave = func(boundary string) {
		if boundary != "begin" {
			return
		}
		if err := os.Rename(statePath, blockedPath); err != nil {
			t.Fatalf("move state aside: %v", err)
		}
		if err := os.Mkdir(statePath, 0o700); err != nil {
			t.Fatalf("block state destination: %v", err)
		}
		blocked = true
	}
	unblock := func() {
		if !blocked {
			return
		}
		if err := os.Remove(statePath); err != nil {
			t.Fatalf("remove destination blocker: %v", err)
		}
		if err := os.Rename(blockedPath, statePath); err != nil {
			t.Fatalf("restore state: %v", err)
		}
		blocked = false
	}
	t.Cleanup(unblock)

	_, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], resolved, previous)
	unblock()
	// The blocked destination also fails the run's final state save, which is
	// part of the failure being exercised.
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("error = %v, want a state persistence failure while the WAL begin is blocked", err)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := persisted.InstallAttempts[upgradeHookTool]; !exists {
		t.Fatalf("hook boundary was lost when the replacement WAL save failed: %+v", persisted.InstallAttempts)
	}
	if len(persisted.ReplacementTransactions) != 0 {
		t.Fatalf("failed WAL begin left a transaction: %+v", persisted.ReplacementTransactions)
	}
	if got := persisted.Tools[upgradeHookTool].Version; got != "1.0.0" {
		t.Fatalf("tracked version = %q, want 1.0.0", got)
	}
}

func TestResolvedUpgradeRejectsExcludedDangerousCandidateBeforeMutation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	schema, err := config.ParseProjectSchemaBytes("schema.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="npm", config={pkg="demo", version="2.0.0", pre_install={run=["dangerous"]}}}]
candidate_order=[]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := schema.Tools["demo"]
	resolved := plan.New("demo", "npm", true)
	resolved.Identity.Package = "demo"
	resolved.Identity.Version = "2.0.0"
	for _, allow := range []bool{false, true} {
		runner := &run.FakeRunner{}
		ex := New()
		WithRunner(runner)(ex)
		WithOutput(io.Discard)(ex)
		if allow {
			WithAllowArbitraryCode()(ex)
		}
		_, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], &resolved, depstate.ToolState{})
		if err == nil || !strings.Contains(err.Error(), "not selected") {
			t.Fatalf("allow=%v: error=%v, want selection refusal", allow, err)
		}
		if len(runner.Calls) != 0 {
			t.Fatalf("allow=%v: runner invoked: %+v", allow, runner.Calls)
		}
	}
}

func TestResolvedUpgradeChecksExactCandidateForArbitraryCode(t *testing.T) {
	tool, resolved := upgradeToolAndPlan(t, false)
	declared := tool.Methods[0]
	method := *declared
	method.DeclaredCandidate = declared
	method.PreInstall = []config.Hook{{Run: []string{"dangerous"}}}
	schema := &config.Schema{Tools: map[string]*config.Tool{tool.Name: tool}}
	ex := New()
	_, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, &method, resolved, depstate.ToolState{})
	if err == nil || !strings.Contains(err.Error(), "--allow-arbitrary-code") {
		t.Fatalf("error=%v, want arbitrary-code refusal", err)
	}
}

func TestPreparedUpgradeReleasesStateBeforeReport(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	previous := seedTrackedUpgrade(t, "1.0.0")
	tool, resolved := upgradeToolAndPlan(t, true)
	tool.Methods[0].Requires = []string{"helper"}
	schema := &config.Schema{Tools: map[string]*config.Tool{
		upgradeHookTool: tool,
		"helper": {Name: "helper", DependencyOnly: true, Methods: []*config.MethodCandidate{
			{Kind: "npm", Config: map[string]any{"pkg": "helper", "version": "1.0.0"}},
		}},
	}}
	adapter := &replacementRecoveryAdapter{
		executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "npm"}},
		installed:               map[string]string{upgradeHookTool: "1.0.0"},
	}
	ex := newUpgradeHookExecutor(t, &run.FakeRunner{}, adapter)
	result, err := ex.ExecuteResolvedUpgradeCandidate(context.Background(), schema, "linux", tool, tool.Methods[0], resolved, previous)
	if err != nil || result.Status != StatusInstalled {
		t.Fatalf("prepared upgrade: %+v, %v", result, err)
	}
	st, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.InstallAttempts)+len(st.PreparationJournals)+len(st.ReplacementTransactions) != 0 || st.Tools[upgradeHookTool].Version != "2.0.0" || len(st.OwnedResources) != 1 {
		t.Fatalf("incomplete prepared upgrade: %+v", st)
	}
}
