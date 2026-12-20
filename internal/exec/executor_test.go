package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
	"github.com/Khorea1/depengine/internal/state"
)

type sequenceRunner struct {
	calls   []run.FakeCall
	results []run.Result
}

func (r *sequenceRunner) Run(_ context.Context, name string, args ...string) run.Result {
	r.calls = append(r.calls, run.FakeCall{Name: name, Args: append([]string(nil), args...)})
	if len(r.results) == 0 {
		return run.Result{}
	}
	result := r.results[0]
	r.results = r.results[1:]
	return result
}

type testMockAdapter struct {
	kindValue     string
	availableFunc func() bool
	checkFunc     func(string) bool
	installFunc   func(string) error
	stateful      bool
	installedMu   sync.Mutex
	installed     map[string]bool
}

func (m *testMockAdapter) Kind() string { return m.kindValue }
func (m *testMockAdapter) Available(ctx context.Context, rn run.Runner) bool {
	if m.availableFunc != nil {
		return m.availableFunc()
	}
	return true
}
func (m *testMockAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	if m.checkFunc != nil {
		return m.checkFunc(tool.Name)
	}
	m.installedMu.Lock()
	installed := m.installed[tool.Name]
	m.installedMu.Unlock()
	return installed
}
func (m *testMockAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	if m.installFunc != nil {
		if err := m.installFunc(tool.Name); err != nil {
			return err
		}
	}
	if m.stateful {
		m.installedMu.Lock()
		if m.installed == nil {
			m.installed = make(map[string]bool)
		}
		m.installed[tool.Name] = true
		m.installedMu.Unlock()
	}
	return nil
}

func (m *testMockAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent != nil {
		resolved := intent.Clone()
		return &resolved, nil
	}
	if tool == nil || method == nil {
		return nil, errors.New("test adapter requires tool and method intent")
	}
	resolved := plan.New(tool.Name, method.Kind, false)
	return &resolved, nil
}

func (m *testMockAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if m.Check(ctx, rn, tool, mc) {
		observation := plan.Observation{Presence: plan.PresencePresent}
		if pkg := packageName(tool, mc); pkg != "" {
			observation.Identity.Package = pkg
			observation.KnownFields = []plan.IdentityField{plan.FieldPackage}
		}
		return observation, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}

func (m *testMockAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}

func (*testMockAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test adapter does not support removal")
}

func (*testMockAdapter) CanRemove() bool { return false }

func (*testMockAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (*testMockAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func statefulMockAdapter(kind string) *testMockAdapter {
	return &testMockAdapter{kindValue: kind, stateful: true}
}

var _ AdapterV2 = (*testMockAdapter)(nil)

// blockingMockAdapter is an adapter whose Install blocks until the context is
// cancelled or a value is sent on block. Used to test timeout behavior.
type blockingMockAdapter struct {
	v2TestStub
	kindValue     string
	availableFunc func() bool
	checkFunc     func(string) bool
	block         chan struct{}
	started       chan string
}

func (m *blockingMockAdapter) Kind() string { return m.kindValue }
func (m *blockingMockAdapter) Available(ctx context.Context, rn run.Runner) bool {
	if m.availableFunc != nil {
		return m.availableFunc()
	}
	return true
}
func (m *blockingMockAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	if m.checkFunc != nil {
		return m.checkFunc(tool.Name)
	}
	return false
}
func (m *blockingMockAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if m.Check(ctx, rn, tool, mc) {
		return plan.Observation{Presence: plan.PresencePresent}, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}
func (m *blockingMockAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}

func (m *blockingMockAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	if m.started != nil {
		m.started <- tool.Name
	}
	select {
	case <-m.block:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// v2TestStub supplies the AdapterV2 methods beyond the legacy
// testMockAdapter surface, so specialized test doubles become full V2
// adapters by embedding both. Doubles override individual stub methods to
// script their behavior; the stub defaults are inert (absent presence,
// cloned plans, no-op install, no removal, assumed availability, no host
// constraints).
type v2TestStub struct{}

func (v2TestStub) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (v2TestStub) Observe(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) (plan.Observation, error) {
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}

func (v2TestStub) InstallResolved(context.Context, run.Runner, *config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan) error {
	return nil
}

func (v2TestStub) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test double does not support removal")
}

func (v2TestStub) CanRemove() bool { return false }

func (v2TestStub) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (v2TestStub) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

// availabilityMockAdapter is a testMockAdapter that also implements
// AvailabilityChecker, so tests can simulate a native-style adapter that
// distinguishes "not installed" from "doesn't exist in any repo" — the
// distinction that fixes the `simple = [...]` phantom-candidate bug.
type availabilityMockAdapter struct {
	testMockAdapter
	checkAvailableFunc func(string) bool
}

type compatibilityMockAdapter struct {
	testMockAdapter
	err error
}

type resolvingCompatibilityMockAdapter struct {
	testMockAdapter
	resolvedURL string
}

func (m *availabilityMockAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (m *availabilityMockAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if m.Check(ctx, rn, tool, mc) {
		observation := plan.Observation{Presence: plan.PresencePresent}
		if pkg := packageName(tool, mc); pkg != "" {
			observation.Identity.Package = pkg
			observation.KnownFields = []plan.IdentityField{plan.FieldPackage}
		}
		return observation, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}

func (m *availabilityMockAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}

func (*availabilityMockAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test adapter does not support removal")
}

func (*availabilityMockAdapter) CanRemove() bool { return false }

func (*availabilityMockAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func (m *compatibilityMockAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (m *compatibilityMockAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if m.Check(ctx, rn, tool, mc) {
		return plan.Observation{Presence: plan.PresencePresent}, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}

func (m *compatibilityMockAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}

func (*compatibilityMockAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test adapter does not support removal")
}

func (*compatibilityMockAdapter) CanRemove() bool { return false }

func (*compatibilityMockAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (m *resolvingCompatibilityMockAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	if len(resolved.Artifacts) == 0 {
		resolved.Artifacts = []plan.Artifact{{URL: m.resolvedURL}}
	} else {
		resolved.Artifacts[0].URL = m.resolvedURL
	}
	return &resolved, nil
}

func (m *resolvingCompatibilityMockAdapter) CheckHostCompatibility(_ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan, _ *platform.Facts, _ string) error {
	if strings.HasSuffix(intent.Artifacts[0].URL, ".deb") {
		return &installError{msg: "resolved .deb is incompatible with this host"}
	}
	return nil
}

func (m *resolvingCompatibilityMockAdapter) InstallResolved(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return nil
}

func (m *resolvingCompatibilityMockAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test adapter does not support removal")
}

func (*resolvingCompatibilityMockAdapter) CanRemove() bool { return false }

func (*resolvingCompatibilityMockAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (m *compatibilityMockAdapter) CheckHostCompatibility(_ *config.Tool, _ *config.MethodCandidate, _ *plan.ResolvedInstallPlan, _ *platform.Facts, _ string) error {
	return m.err
}

type elevationMockAdapter struct {
	testMockAdapter
	required     bool
	requiredFunc func(*config.Tool, *config.MethodCandidate) bool
}

func (m *elevationMockAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (m *elevationMockAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if m.Check(ctx, rn, tool, mc) {
		return plan.Observation{Presence: plan.PresencePresent}, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}

func (m *elevationMockAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}

func (*elevationMockAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return errors.New("test adapter does not support removal")
}

func (*elevationMockAdapter) CanRemove() bool { return false }

func (*elevationMockAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (*elevationMockAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func (m *elevationMockAdapter) RequiresElevation(tool *config.Tool, mc *config.MethodCandidate) bool {
	if m.requiredFunc != nil {
		return m.requiredFunc(tool, mc)
	}
	return m.required
}

type elevationTrackingRunner struct {
	run.FakeRunner
	starts int
	stops  int
}

func (r *elevationTrackingRunner) StartElevationSession(context.Context) (func(), error) {
	r.starts++
	return func() { r.stops++ }, nil
}

func (m *availabilityMockAdapter) CheckAvailable(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	if m.checkAvailableFunc != nil {
		return m.checkAvailableFunc(tool.Name)
	}
	return true
}

type installError struct{ msg string }

func (e *installError) Error() string { return e.msg }

func mockSchema(tools ...string) *config.Schema {
	s := &config.Schema{
		Defaults: config.Defaults{
			Manager:     "native",
			MethodOrder: []string{"native"},
		},
		Tools: map[string]*config.Tool{},
	}
	for _, name := range tools {
		s.Tools[name] = &config.Tool{
			Name:     name,
			IsSimple: true,
			Methods:  []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": name}}},
		}
	}
	return s
}

func TestExecutorFallback(t *testing.T) {
	methodA := &testMockAdapter{kindValue: "cargo"}
	methodB := statefulMockAdapter("pipx")

	methodA.installFunc = func(string) error {
		return errors.Join(ErrInstallNotStarted, &installError{msg: "methodA did not start"})
	}
	methodA.availableFunc = func() bool { return true }
	methodA.checkFunc = func(string) bool { return false }

	methodB.installFunc = func(string) error { return nil }
	methodB.availableFunc = func() bool { return true }

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(methodA, methodB)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"cargo", "pipx"}},
		Tools: map[string]*config.Tool{
			"tool1": {
				Name: "tool1",
				Methods: []*config.MethodCandidate{
					{Kind: "cargo", Config: map[string]any{"pkg": "tool1"}},
					{Kind: "pipx", Config: map[string]any{"pkg": "tool1"}},
				},
			},
		},
	}
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success (fallback), got %d. Tools: %+v", report.Success, report.Tools)
	}
	if report.Tools[0].Method != "pipx" {
		t.Fatalf("expected fallback to pipx, got %s", report.Tools[0].Method)
	}
}

func TestExecutorPreinstallPreventsFallbackAfterInstallError(t *testing.T) {
	primary := &testMockAdapter{
		kindValue: "cargo",
		checkFunc: func(string) bool { return false },
		installFunc: func(string) error {
			return errors.Join(ErrInstallNotStarted, &installError{msg: "primary did not start"})
		},
	}
	fallback := statefulMockAdapter("pipx")
	fallback.installFunc = func(string) error { return nil }
	runner := &run.FakeRunner{}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	WithAllowArbitraryCode()(ex)

	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo", "pipx"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name:       "demo",
				PreInstall: []config.Hook{{Run: []string{"prehook"}}},
				Methods: []*config.MethodCandidate{
					{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
					{Kind: "pipx", Config: map[string]any{"pkg": "demo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed || report.Tools[0].MethodKind != "cargo" || len(report.Tools[0].Methods) != 1 {
		t.Fatalf("result = %+v, want terminal primary failure after pre-hook", report.Tools)
	}
	preHooks := 0
	for _, call := range runner.Calls {
		if call.Name == "prehook" {
			preHooks++
		}
	}
	if preHooks != 1 {
		t.Fatalf("pre-install calls = %d, want only primary candidate; calls=%#v", preHooks, runner.Calls)
	}
	if report.Tools[0].PreinstallDone {
		t.Fatal("PreinstallDone must not claim the failed candidate committed")
	}
}

// TestExecutorFailureAfterPreinstallStopsBeforeFallbackHook verifies that
// even if the first pre-hook completes, a later install error prevents the
// executor from running a second candidate's potentially mutating pre-hook.
func TestExecutorFailureAfterPreinstallStopsBeforeFallbackHook(t *testing.T) {
	primary := &testMockAdapter{
		kindValue:   "primary",
		checkFunc:   func(string) bool { return false },
		installFunc: func(string) error { return &installError{msg: "primary failed"} },
	}
	fallback := &testMockAdapter{
		kindValue: "fallback",
		checkFunc: func(string) bool { return false },
		// No installFunc: the fallback pre-install fails before install is tried.
	}
	runner := &sequenceRunner{results: []run.Result{
		{},            // primary pre-install succeeds
		{ExitCode: 1}, // fallback pre-install fails
	}}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	WithAllowArbitraryCode()(ex)

	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"primary", "fallback"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name:       "demo",
				PreInstall: []config.Hook{{Run: []string{"prehook"}}},
				Methods: []*config.MethodCandidate{
					{Kind: "primary", Config: map[string]any{"pkg": "demo"}},
					{Kind: "fallback", Config: map[string]any{"pkg": "demo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("result = %+v, want terminal failure from the fallback pre-install", report.Tools)
	}
	if !strings.Contains(report.Tools[0].Error, "install outcome unknown") {
		t.Fatalf("result error = %q, want uncertain install outcome", report.Tools[0].Error)
	}
	if report.Tools[0].PreinstallDone {
		t.Fatalf("PreinstallDone = true from the losing candidate; one-time hook success must not masquerade as the running transition's record: %+v", report.Tools[0])
	}
	if len(report.Tools[0].Methods) != 1 || report.Tools[0].Methods[0].Status != "failed" {
		t.Fatalf("method attempts = %+v, want only failed primary", report.Tools[0].Methods)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("pre-hook calls = %v, want no fallback hook", runner.calls)
	}
}

func TestExecutorSkipsHostIncompatibleCandidateAndFallsBack(t *testing.T) {
	blocked := &compatibilityMockAdapter{
		testMockAdapter: testMockAdapter{kindValue: "blocked"},
		err:             &installError{msg: "artifact is incompatible with this host"},
	}
	fallback := &testMockAdapter{kindValue: "fallback"}
	s := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"blocked", "fallback"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{Kind: "blocked", Config: map[string]any{}},
					{Kind: "fallback", Config: map[string]any{}},
				},
			},
		},
	}

	ex := New()
	WithAdapters(blocked, fallback)(ex)
	WithDryRun()(ex)
	WithFacts(&platform.Facts{DistroID: "void", OS: "linux"})(ex)
	report, err := ex.Execute(context.Background(), s, "void")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("tools = %+v", report.Tools)
	}
	got := report.Tools[0]
	if got.Status != StatusWouldInstall || got.Method != "fallback" {
		t.Fatalf("result = %+v, want fallback would-install", got)
	}
	if len(got.Methods) != 2 || got.Methods[0].Status != "skip_unavailable" || got.Methods[1].Status != "success" {
		t.Fatalf("attempts = %+v", got.Methods)
	}
	if !strings.Contains(got.Methods[0].Error, "incompatible") {
		t.Fatalf("first error = %q", got.Methods[0].Error)
	}
}

func TestExecutorChecksResolvedArtifactCompatibilityInDryRunAndInstall(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(map[bool]string{false: "install", true: "dry-run"}[dryRun], func(t *testing.T) {
			blocked := &resolvingCompatibilityMockAdapter{
				testMockAdapter: testMockAdapter{kindValue: "github"},
				resolvedURL:     "https://example.test/releases/tool.deb",
			}
			fallback := &testMockAdapter{kindValue: "fallback"}
			schema := &config.Schema{
				Defaults: config.Defaults{MethodOrder: []string{"github", "fallback"}},
				Tools: map[string]*config.Tool{"tool": {
					Name: "tool",
					Methods: []*config.MethodCandidate{
						{Kind: "github", Config: map[string]any{"repo": "owner/repo", "asset": "tool"}},
						{Kind: "fallback", Config: map[string]any{}},
					},
				}},
			}
			ex := New()
			WithAdapters(blocked, fallback)(ex)
			WithFacts(&platform.Facts{DistroID: "arch", OS: "linux"})(ex)
			if dryRun {
				WithDryRun()(ex)
			}
			report, err := ex.Execute(context.Background(), schema, "arch")
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			got := report.Tools[0]
			if got.Method != "fallback" || len(got.Methods) == 0 || got.Methods[0].Status != "skip_unavailable" {
				t.Fatalf("result = %+v, want resolved github candidate rejected before fallback", got)
			}
			if gotURL := got.Methods[0].PlanIntent.Artifacts[0].URL; !strings.HasSuffix(gotURL, ".deb") {
				t.Fatalf("compatibility plan URL = %q, want resolved .deb", gotURL)
			}
		})
	}
}

func TestExecutorStartsAdapterElevationSession(t *testing.T) {
	adapter := &elevationMockAdapter{
		testMockAdapter: testMockAdapter{kindValue: "elevated"},
		required:        true,
	}
	runner := &elevationTrackingRunner{}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"elevated"}},
		Tools: map[string]*config.Tool{
			"tool": {
				Name:       "tool",
				MethodOnly: []string{"elevated"},
				Methods: []*config.MethodCandidate{
					{Kind: "elevated", Config: map[string]any{}},
				},
			},
		},
	}

	if _, err := ex.Execute(context.Background(), s, "darwin"); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if runner.starts != 1 || runner.stops != 1 {
		t.Fatalf("elevation session starts/stops = %d/%d, want 1/1", runner.starts, runner.stops)
	}
}

func TestExecutorSkipsElevationForGatedNativeMethod(t *testing.T) {
	required := true
	runner := &elevationTrackingRunner{}
	ex := New()
	WithRunner(runner)(ex)
	WithFacts(&platform.Facts{IsAndroid: new(false)})(ex)

	s := mockSchema("tool")
	s.Tools["tool"].Methods[0].When = &config.Condition{IsAndroid: &required}

	if _, err := ex.Execute(context.Background(), s, "debian"); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if runner.starts != 0 || runner.stops != 0 {
		t.Fatalf("elevation session starts/stops = %d/%d, want 0/0", runner.starts, runner.stops)
	}
}

func TestExecutorElevationPreflightUsesEffectiveDistribution(t *testing.T) {
	facts := &platform.Facts{OS: "linux", TargetArch: "x86_64"}
	effectiveEntrypoints := map[string]any{"demo": "bin/demo"}
	tests := []struct {
		name             string
		methodWhen       *config.Condition
		distributionWhen *config.Condition
		sources          []config.Source
		scope            string
		extractTo        string
		want             bool
		wantAdapterCall  bool
	}{
		{
			name:             "method when excludes host",
			methodWhen:       &config.Condition{OS: []string{"windows"}},
			distributionWhen: &config.Condition{OS: []string{"linux"}},
			scope:            "system",
			extractTo:        "/usr/local/lib/demo",
		},
		{
			name:             "distribution excludes host",
			distributionWhen: &config.Condition{OS: []string{"windows"}},
			scope:            "system",
			extractTo:        "/usr/local/lib/demo",
		},
		{
			name:             "ineligible distribution ignores privileged source",
			distributionWhen: &config.Condition{OS: []string{"windows"}},
			sources:          []config.Source{{Kind: "apt-ppa"}},
			scope:            "user",
		},
		{
			name:             "user method sees effective overrides",
			distributionWhen: &config.Condition{OS: []string{"linux"}},
			scope:            "user",
			extractTo:        "~/.local/share/demo",
			wantAdapterCall:  true,
		},
		{
			name:             "system method remains elevated",
			distributionWhen: &config.Condition{OS: []string{"linux"}},
			scope:            "system",
			extractTo:        "/usr/local/lib/demo",
			want:             true,
			wantAdapterCall:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *config.MethodCandidate
			adapter := &elevationMockAdapter{
				testMockAdapter: testMockAdapter{kindValue: "elevated"},
				requiredFunc: func(_ *config.Tool, method *config.MethodCandidate) bool {
					seen = method
					if method.Config["scope"] != tc.scope {
						t.Errorf("effective scope = %v, want %q", method.Config["scope"], tc.scope)
					}
					if tc.extractTo != "" {
						if got := method.Config["extract_to"]; got != tc.extractTo {
							t.Errorf("effective extract_to = %v, want %q", got, tc.extractTo)
						}
						if got := method.Config["entrypoints"]; !reflect.DeepEqual(got, effectiveEntrypoints) {
							t.Errorf("effective entrypoints = %#v, want %#v", got, effectiveEntrypoints)
						}
					}
					return method.Config["scope"] == "system"
				},
			}
			ex := New()
			WithFacts(facts)(ex)
			WithAdapters(adapter)(ex)
			distributions := []config.Distribution(nil)
			if tc.distributionWhen != nil {
				distributions = []config.Distribution{{
					When:         tc.distributionWhen,
					ExtractTo:    tc.extractTo,
					HasExtractTo: true,
					Entrypoints:  map[string]string{"demo": "bin/demo"},
				}}
			}
			tool := &config.Tool{
				Name:       "demo",
				MethodOnly: []string{"elevated"},
				Methods: []*config.MethodCandidate{{
					Kind: "elevated",
					When: tc.methodWhen,
					Config: map[string]any{
						"scope":      tc.scope,
						"extract_to": "/base/payload",
						"asset":      "release.tar.gz",
					},
					Sources:       tc.sources,
					Distributions: distributions,
				}},
			}
			rc := ex.newRunContext(context.Background(), &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, "unknown")
			if got := ex.needsElevation(rc); got != tc.want {
				t.Fatalf("needsElevation() = %v, want %v", got, tc.want)
			}
			if (seen != nil) != tc.wantAdapterCall {
				t.Fatalf("RequiresElevation called = %v, want %v", seen != nil, tc.wantAdapterCall)
			}
		})
	}
}

func TestExecutorMethodOnlyExcludesDeclaredFallback(t *testing.T) {
	var tried []string
	cargo := &testMockAdapter{kindValue: "cargo", installFunc: func(string) error {
		tried = append(tried, "cargo")
		return &installError{msg: "failed"}
	}}
	http := &testMockAdapter{kindValue: "http", installFunc: func(string) error {
		tried = append(tried, "http")
		return nil
	}}
	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithDefaultMethodOrder([]string{"cargo", "http"})(ex)
	WithAdapters(cargo, http)(ex)
	tool := &config.Tool{
		Name:       "tool",
		MethodOnly: []string{"cargo"},
		Methods: []*config.MethodCandidate{
			{Kind: "cargo", Config: map[string]any{"pkg": "tool"}},
			{Kind: "http", Config: map[string]any{"url": "https://example.com/tool"}},
		},
	}
	ctx := context.Background()
	rc := ex.newRunContext(ctx, nil, "")
	result := &ToolResult{Tool: tool.Name}
	ex.tryMethods(ctx, rc, tool, result, time.Now())
	if strings.Join(tried, ",") != "cargo" {
		t.Fatalf("tried methods = %v, want only cargo", tried)
	}
}

func TestExplainToolRejectsUnavailableCandidateLikeExecute(t *testing.T) {
	adapter := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "native",
			checkFunc: func(string) bool { return false },
		},
		checkAvailableFunc: func(string) bool { return false },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(adapter)(ex)
	tool := &config.Tool{
		Name:       "phantom",
		MethodOnly: []string{"native"},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "phantom"}},
		},
	}

	attempts := ex.ExplainTool(context.Background(), tool, "unknown")
	if len(attempts) != 1 {
		t.Fatalf("attempt count = %d, want 1: %+v", len(attempts), attempts)
	}
	if attempts[0].Status != "skip_unavailable" {
		t.Fatalf("status = %q, want skip_unavailable: %+v", attempts[0].Status, attempts[0])
	}
	if !strings.Contains(attempts[0].Error, "package not found in repo/index") {
		t.Fatalf("reason = %q, want repo/index availability failure", attempts[0].Error)
	}
}

func TestExecutorDoesNotMutatePreexistingSourcesForUnavailableCandidate(t *testing.T) {
	runner := &sequenceRunner{results: []run.Result{{Stdout: []byte("vendor/tools\n")}}}
	adapter := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "cargo",
			checkFunc: func(string) bool { return false },
		},
		checkAvailableFunc: func(string) bool { return false },
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo"}},
		Tools: map[string]*config.Tool{
			"phantom": {
				Name:       "phantom",
				MethodOnly: []string{"cargo"},
				Methods: []*config.MethodCandidate{{
					Kind:    "cargo",
					Config:  map[string]any{"pkg": "phantom"},
					Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}},
				}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "unknown")
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusSkippedUnavailable {
		t.Fatalf("report = %+v, want unavailable candidate", report.Tools)
	}
	if len(report.Tools[0].Methods) != 1 || report.Tools[0].Methods[0].Status != "skip_unavailable" {
		t.Fatalf("methods = %+v, want availability rejection after capability gating", report.Tools[0].Methods)
	}
	if len(runner.calls) != 1 || runner.calls[0].Name != "brew" || len(runner.calls[0].Args) != 1 || runner.calls[0].Args[0] != "tap" {
		t.Fatalf("unavailable candidate source calls=%v, want one read-only presence probe", runner.calls)
	}
}

func TestExecutorRechecksAvailabilityAfterMissingSourcePreparation(t *testing.T) {
	runner := &sequenceRunner{results: []run.Result{{}, {}}}
	availabilityChecks := 0
	installs := 0
	adapter := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "cargo",
			stateful:  true,
			installFunc: func(string) error {
				installs++
				return nil
			},
		},
		checkAvailableFunc: func(string) bool {
			availabilityChecks++
			// The repository/index answer is authoritative only after the declared
			// source has been added. The old ordering called this before either
			// source operation and therefore rejected the candidate.
			return len(runner.calls) >= 2
		},
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo"}},
		Tools: map[string]*config.Tool{
			"from-extra-repo": {
				Name:       "from-extra-repo",
				MethodOnly: []string{"cargo"},
				Methods: []*config.MethodCandidate{{
					Kind:    "cargo",
					Config:  map[string]any{"pkg": "from-extra-repo"},
					Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}},
				}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "unknown")
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusInstalled {
		t.Fatalf("report = %+v, want source-backed install", report.Tools)
	}
	if availabilityChecks != 1 {
		t.Fatalf("availability checks = %d, want one post-prepare check", availabilityChecks)
	}
	if installs != 1 {
		t.Fatalf("installs = %d, want 1", installs)
	}
	if len(runner.calls) != 2 || runner.calls[0].Name != "brew" || runner.calls[1].Name != "brew" || len(runner.calls[1].Args) < 2 || runner.calls[1].Args[0] != "tap" || runner.calls[1].Args[1] != "vendor/tools" {
		t.Fatalf("source calls=%v, want probe then add before availability check", runner.calls)
	}
}

func TestExecutorRollsBackMissingSourceWhenPostPrepareAvailabilityFails(t *testing.T) {
	runner := &sequenceRunner{results: []run.Result{
		{},
		{},
		{Stdout: []byte("vendor/tools\n")},
		{},
	}}
	fallbackInstalls := 0
	primary := &availabilityMockAdapter{
		testMockAdapter:    testMockAdapter{kindValue: "cargo", checkFunc: func(string) bool { return false }},
		checkAvailableFunc: func(string) bool { return false },
	}
	fallback := &testMockAdapter{
		kindValue: "http",
		stateful:  true,
		installFunc: func(string) error {
			fallbackInstalls++
			return nil
		},
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo", "http"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{Kind: "cargo", Config: map[string]any{"pkg": "demo"}, Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}}},
					{Kind: "http", Config: map[string]any{"url": "https://demo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusInstalled || report.Tools[0].MethodKind != "http" {
		t.Fatalf("report=%+v, want fallback http install", report.Tools)
	}
	if fallbackInstalls != 1 {
		t.Fatalf("fallback installs=%d, want 1", fallbackInstalls)
	}
	if len(runner.calls) != 4 {
		t.Fatalf("source calls=%v, want probe/add/rollback-probe/remove", runner.calls)
	}
	if got := runner.calls[3]; got.Name != "brew" || len(got.Args) != 2 || got.Args[0] != "untap" || got.Args[1] != "vendor/tools" {
		t.Fatalf("rollback call=%v", got)
	}
}

func TestExecutorRollsBackAddedSourcesWithoutUnsafeFallback(t *testing.T) {
	runner := &sequenceRunner{results: []run.Result{
		{},
		{},
		{Stdout: []byte("vendor/tools\n")},
		{},
	}}
	primary := &testMockAdapter{
		kindValue:   "cargo",
		checkFunc:   func(string) bool { return false },
		installFunc: func(string) error { return &installError{msg: "primary failed"} },
	}
	fallback := &testMockAdapter{
		kindValue:   "http",
		stateful:    true,
		installFunc: func(string) error { return nil },
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo", "http"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{Kind: "cargo", Config: map[string]any{"pkg": "demo"}, Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}}},
					{Kind: "http", Config: map[string]any{"url": "https://demo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed || report.Tools[0].MethodKind != "cargo" || len(report.Tools[0].Methods) != 1 {
		t.Fatalf("report=%+v, want uncertain primary failure without fallback", report.Tools)
	}
	if len(runner.calls) != 4 {
		t.Fatalf("source calls=%v, want check/add/check/remove", runner.calls)
	}
	if got := runner.calls[3]; got.Name != "brew" || len(got.Args) != 2 || got.Args[0] != "untap" || got.Args[1] != "vendor/tools" {
		t.Fatalf("rollback call=%v", got)
	}
}

func TestExecutorStopsFallbackWhenSourceAddOutcomeIsAmbiguous(t *testing.T) {
	runner := &sequenceRunner{results: []run.Result{
		{},
		{Err: context.DeadlineExceeded, ExitCode: 1},
		{Err: context.DeadlineExceeded, ExitCode: 1},
	}}
	fallbackInstalls := 0
	primary := &testMockAdapter{kindValue: "cargo", checkFunc: func(string) bool { return false }}
	fallback := &testMockAdapter{
		kindValue: "http",
		stateful:  true,
		installFunc: func(string) error {
			fallbackInstalls++
			return nil
		},
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo", "http"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{Kind: "cargo", Config: map[string]any{"pkg": "demo"}, Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}}},
					{Kind: "http", Config: map[string]any{"url": "https://demo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("report=%+v, want failed ambiguous preparation", report.Tools)
	}
	if !strings.Contains(report.Tools[0].Error, "source preparation outcome is ambiguous") {
		t.Fatalf("error=%q", report.Tools[0].Error)
	}
	if fallbackInstalls != 0 {
		t.Fatalf("fallback installs=%d; ambiguous host mutation must stop fallback", fallbackInstalls)
	}
}

func TestExplainToolPrefersCandidateLabel(t *testing.T) {
	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithDefaultMethodOrder([]string{"github", "native"})(ex)
	WithAdapters(&testMockAdapter{kindValue: "github"}, &testMockAdapter{kindValue: "native"})(ex)
	tool := &config.Tool{
		Name:         "tool",
		MethodPrefer: []string{"gh_linux"},
		Methods: []*config.MethodCandidate{
			{Kind: "github", Label: "gh_apk"},
			{Kind: "github", Label: "gh_linux"},
			{Kind: "native"},
		},
	}
	attempts := ex.ExplainTool(context.Background(), tool, "unknown")
	if len(attempts) != 3 || attempts[0].DisplayName() != "gh_linux" {
		t.Fatalf("attempt order = %+v, want gh_linux first with fallbacks retained", attempts)
	}
	if attempts[0].Kind != "github" || attempts[0].Label != "gh_linux" {
		t.Fatalf("attempt = %+v, want resolved kind github with label gh_linux", attempts[0])
	}
	if attempts[2].Kind != "native" || attempts[2].Label != "" {
		t.Fatalf("attempt = %+v, want unlabeled native kind", attempts[2])
	}
}

func TestExecuteAttemptCarriesResolvedKindForLabeledCandidate(t *testing.T) {
	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(&testMockAdapter{kindValue: "github", availableFunc: func() bool { return true }, checkFunc: func(string) bool { return false }})(ex)
	WithDryRun()(ex)
	s := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"github"}},
		Tools: map[string]*config.Tool{
			"tool": {Name: "tool", Methods: []*config.MethodCandidate{
				{Kind: "github", Label: "gh_custom", Config: map[string]any{"repo": "org/demo", "asset": "demo.tar.gz"}},
			}},
		},
	}
	report, err := ex.Execute(context.Background(), s, "unknown")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(report.Tools) != 1 || len(report.Tools[0].Methods) != 1 {
		t.Fatalf("report = %+v, want one tool with one attempt", report)
	}
	got := report.Tools[0].Methods[0]
	if got.Kind != "github" || got.Label != "gh_custom" || got.DisplayName() != "gh_custom" {
		t.Fatalf("attempt = %+v, want kind github with label gh_custom", got)
	}
}

// TestExecutorSyncFailureDoesNotAbortUnrelatedTools reproduces the audit's
// Achado 1 (findings.md): apt-get update returns exit 100 if ANY configured
// repo is broken (e.g. a dead third-party PPA), even when every repo the
// requested packages actually live in is perfectly fine. That single
// unrelated sync failure must not veto tools whose install method has
// nothing to do with the native package manager (http, git, cargo, go...),
// and per SyncManager.Sync's own doc comment ("logs warning on failure but
// does not abort — install may still work from local cache") it should not
// veto the native tool outright either. Before the fix, Execute returned a
// fatal error before either tool was attempted.
func TestExecutorSyncFailureDoesNotAbortUnrelatedTools(t *testing.T) {
	native := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}
	httpAdapter := &testMockAdapter{
		kindValue:     "http",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	// Exit 100 mirrors a real `apt-get update` failure from an unrelated
	// broken repo (see findings.md reproduction: nodesource 403 / expired
	// signing key).
	WithRunner(&run.FakeRunner{ExitCode: 100, Stderr: "E: Failed to fetch ... 403 Forbidden"})(ex)
	WithAdapters(native, httpAdapter)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native"}},
		Tools: map[string]*config.Tool{
			"fastfetch": {
				Name:    "fastfetch",
				Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "fastfetch"}}},
			},
			"somehttp": {
				Name:    "somehttp",
				Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.com/x"}}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), s, "debian")
	if err != nil {
		t.Fatalf("Execute aborted the whole run on a sync failure: %v", err)
	}
	if report.Success != 2 {
		t.Fatalf("expected both tools to be attempted despite the sync failure, got %d successes. Tools: %+v", report.Success, report.Tools)
	}
}

// TestExecutorSkipsPhantomNativeCandidate reproduces the reported bug:
// a `simple = [...]` tool always gets a native MethodCandidate (see
// schema.go normalizeTools), even when the package doesn't exist in any
// repo. Without an availability check, Check()==false alone made the
// dry-run report "would install" for packages that can never actually
// install. This asserts that when the adapter can tell the package isn't
// a real candidate, the executor skips it instead of reporting
// StatusWouldInstall or attempting a real Install.
func TestExecutorSkipsPhantomNativeCandidate(t *testing.T) {
	installCalled := false
	ghost := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "native",
			checkFunc: func(string) bool { return false }, // not installed
			installFunc: func(string) error {
				installCalled = true
				return nil
			},
		},
		checkAvailableFunc: func(string) bool { return false }, // doesn't exist in repo
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(ghost)(ex)
	ex.dryRun = true

	s := mockSchema("serpantinumd")
	report, err := ex.Execute(context.Background(), s, "void")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.WouldInstall != 0 {
		t.Fatalf("phantom candidate should not be reported as would-install, got WouldInstall=%d: %+v", report.WouldInstall, report.Tools)
	}
	if report.Tools[0].Status != StatusSkippedUnavailable {
		t.Fatalf("expected StatusSkippedUnavailable for a package absent from the repo, got %v", report.Tools[0].Status)
	}
	if installCalled {
		t.Fatal("Install should never be attempted for a package that doesn't exist in the repo")
	}
}

// TestExecutorFallsBackWhenNativeUnavailable checks that when the native
// candidate isn't a real package, the engine falls through to the next
// method_order entry (e.g. cargo) rather than getting stuck on the
// phantom native candidate.
func TestExecutorFallsBackWhenNativeUnavailable(t *testing.T) {
	native := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "native",
			checkFunc: func(string) bool { return false },
			installFunc: func(string) error {
				t.Fatal("native Install should not be called for a nonexistent package")
				return nil
			},
		},
		checkAvailableFunc: func(string) bool { return false },
	}
	cargo := &testMockAdapter{
		kindValue:   "cargo",
		stateful:    true,
		installFunc: func(string) error { return nil },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(native, cargo)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native", "cargo"}},
		Tools: map[string]*config.Tool{
			"serpantinumd": {
				Name: "serpantinumd",
				Methods: []*config.MethodCandidate{
					{Kind: "native", Config: map[string]any{"pkg": "serpantinumd"}},
					{Kind: "cargo", Config: map[string]any{"pkg": "serpantinumd"}},
				},
			},
		},
	}
	report, err := ex.Execute(context.Background(), s, "void")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected fallback to cargo to succeed, got %+v", report.Tools)
	}
	if report.Tools[0].Method != "cargo" {
		t.Fatalf("expected method cargo, got %s", report.Tools[0].Method)
	}
}

func TestExecutorSkipsWhenCondition(t *testing.T) {
	mockA := &testMockAdapter{kindValue: "debian-only"}
	mockA.availableFunc = func() bool { return true }
	mockA.checkFunc = func(string) bool { return false }
	mockA.installFunc = func(string) error { return nil }

	// Also register a fallback that works on arch.
	mockB := &testMockAdapter{kindValue: "cargo", stateful: true}
	mockB.availableFunc = func() bool { return true }
	mockB.installFunc = func(string) error { return nil }

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mockA, mockB)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"debian-only", "cargo"}},
		Tools: map[string]*config.Tool{
			"tool1": {
				Name: "tool1",
				Methods: []*config.MethodCandidate{
					{Kind: "debian-only", When: &config.Condition{DistroFamily: []string{"debian"}}},
					{Kind: "cargo", Config: map[string]any{"pkg": "tool1"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// First method skipped (when), second succeeds.
	if report.Success != 1 {
		t.Fatalf("expected 1 success (fallback after when skip), got %d", report.Success)
	}
}

func TestExecutorReportsWhenAllMethodsAreGated(t *testing.T) {
	availableCalled := false
	adapter := &testMockAdapter{
		kindValue: "linux-only",
		availableFunc: func() bool {
			availableCalled = true
			return true
		},
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "darwin"})(ex)

	s := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"linux-only"}},
		Tools: map[string]*config.Tool{
			"tool": {
				Name: "tool",
				Methods: []*config.MethodCandidate{
					{Kind: "linux-only", When: &config.Condition{OS: []string{"linux"}}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), s, "darwin")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusSkippedWhen {
		t.Fatalf("tool result = %+v, want StatusSkippedWhen", report.Tools)
	}
	if report.Skipped != 1 {
		t.Fatalf("skipped = %d, want 1", report.Skipped)
	}
	if availableCalled {
		t.Fatal("Available should not run for a gated method")
	}
}

func TestExecutorBlocksDependentWhenRequirementIsGated(t *testing.T) {
	var installed []string
	adapter := &testMockAdapter{
		kindValue:   "mock",
		installFunc: func(name string) error { installed = append(installed, name); return nil },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "darwin"})(ex)

	s := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"mock"}},
		Tools: map[string]*config.Tool{
			"dependency": {
				Name: "dependency",
				Methods: []*config.MethodCandidate{
					{Kind: "mock", When: &config.Condition{OS: []string{"linux"}}},
				},
			},
			"dependent": {
				Name:     "dependent",
				Requires: []string{"dependency"},
				Methods:  []*config.MethodCandidate{{Kind: "mock"}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), s, "darwin")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(installed) != 0 {
		t.Fatalf("installed = %v, want no installation attempts", installed)
	}
	if report.Skipped != 1 || report.Failed != 1 {
		t.Fatalf("report counts = skipped %d, failed %d; want 1/1", report.Skipped, report.Failed)
	}
	if got := report.Tools[1]; got.Tool != "dependent" || got.Status != StatusFailed || !strings.Contains(got.Error, "requires failed dependency: dependency") {
		t.Fatalf("dependent result = %+v, want failed requirement", got)
	}
}

func TestExecutorAllMethodsFail(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		installFunc:   func(string) error { return &installError{msg: "all fail"} },
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return false },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	report, err := ex.Execute(context.Background(), s, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Failed != 1 {
		t.Fatalf("expected 1 failed, got %d", report.Failed)
	}
}

func TestExecutorAlreadyInstalled(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		checkFunc:     func(string) bool { return true },
		availableFunc: func() bool { return true },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Already != 1 {
		t.Fatalf("expected 1 already, got %d", report.Already)
	}
}

func TestExecutorAdapterUnavailable(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "some-adapter",
		availableFunc: func() bool { return false },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "some-adapter", MethodOrder: []string{"some-adapter"}},
		Tools: map[string]*config.Tool{
			"tool1": {
				Name: "tool1",
				Methods: []*config.MethodCandidate{
					{Kind: "some-adapter", Config: map[string]any{"pkg": "tool1"}},
				},
			},
		},
	}
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Skipped != 1 {
		t.Fatalf("expected 1 skipped (unavailable), got %d. Tools: %+v", report.Skipped, report.Tools)
	}
}

func TestExecutorDryRun(t *testing.T) {
	installCalled := false
	sentinel := filepath.Join(t.TempDir(), "adapter-install-created")
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return false },
	}
	mock.installFunc = func(string) error {
		installCalled = true
		return os.WriteFile(sentinel, []byte("mutated"), 0o600)
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	ex.dryRun = true

	s := mockSchema("tool1")
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if installCalled {
		t.Fatal("Install should not be called in dry-run")
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("dry-run called adapter Install and mutated host state: sentinel stat err=%v", err)
	}
	if report.Success != 0 {
		t.Fatalf("expected 0 success in dry-run, got %d", report.Success)
	}
}

func TestDryRunShowsDependenciesAndEvaluatedCandidates(t *testing.T) {
	var out bytes.Buffer
	ex := New()
	WithOutput(&out)(ex)
	WithDryRun()(ex)
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": {Name: "app", Requires: []string{"library", "windows-helper"}, RequiresWhen: map[string]*config.Condition{"windows-helper": {OS: []string{"windows"}}}},
	}}
	WithFacts(&platform.Facts{OS: "linux"})(ex)
	rc := ex.newRunContext(context.Background(), s, "")
	result := ToolResult{
		Tool: "app", Status: StatusWouldInstall, Method: "second", MethodKind: "cargo",
		Methods: []MethodAttempt{
			{Kind: "native", Status: "skip_unavailable"},
			{Kind: "cargo", Label: "second", Status: "success"},
		},
	}
	ex.recordToolResult(context.Background(), rc, &result)
	text := out.String()
	for _, want := range []string{
		"tool dependencies: library",
		"evaluated candidates (later candidates, if any, were not evaluated)",
		`kind="native" label="": skip_unavailable`,
		`kind="cargo" label="second": would install`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, "windows-helper") {
		t.Fatalf("preview included a dependency excluded on this host: %s", text)
	}
	if strings.Index(text, `kind="native"`) > strings.Index(text, `kind="cargo"`) {
		t.Fatalf("candidate order changed: %s", text)
	}
}

func TestDryRunLabelsDependenciesWhenFactsUnavailable(t *testing.T) {
	var out bytes.Buffer
	ex := New()
	WithOutput(&out)(ex)
	WithDryRun()(ex)
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": {Name: "app", Requires: []string{"helper"}, RequiresWhen: map[string]*config.Condition{"helper": {OS: []string{"windows"}}}},
	}}
	rc := ex.newRunContext(context.Background(), s, "")
	ex.recordToolResult(context.Background(), rc, &ToolResult{Tool: "app", Status: StatusWouldInstall})
	if !strings.Contains(out.String(), "declared tool dependencies (conditions not evaluated): helper") {
		t.Fatalf("preview implies an unevaluated dependency is effective: %s", out.String())
	}
}

func hasAttributedOutputLine(output, tool, phase string, details ...string) bool {
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, tool) || !strings.Contains(line, phase) {
			continue
		}
		matched := true
		for _, detail := range details {
			if !strings.Contains(line, detail) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func TestExecutorDryRunHooksArePlanOnly(t *testing.T) {
	preSentinel := filepath.Join(t.TempDir(), "pre-created")
	postSentinel := filepath.Join(t.TempDir(), "post-created")

	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return false },
	}

	var output bytes.Buffer
	ex := New()
	WithRunner(run.OSExecRunner{})(ex)
	WithAdapters(mock)(ex)
	WithAllowArbitraryCode()(ex)
	WithDryRun()(ex)
	WithOutput(&output)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"sh", "-c", "touch " + preSentinel}}}
	s.Tools["tool1"].PostInstall = []config.Hook{{Run: []string{"sh", "-c", "touch " + postSentinel}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.WouldInstall != 1 {
		t.Fatalf("expected one planned install, got report: %+v", report)
	}
	for _, path := range []string{preSentinel, postSentinel} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("dry-run hook mutated host state: %s exists (stat err=%v)", path, err)
		}
	}
	got := output.String()
	if !hasAttributedOutputLine(got, "tool1", "pre-install", "would run") || !hasAttributedOutputLine(got, "tool1", "post-install", "would run") {
		t.Fatalf("dry-run output must attribute planned hooks to their tool and phase, got:\n%s", got)
	}
}

func TestExecutorDryRunDoesNotSyncNativeIndex(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return false },
	}

	ex := New()
	WithRunner(fr)(ex)
	WithAdapters(mock)(ex)
	WithDryRun()(ex)

	if _, err := ex.Execute(context.Background(), mockSchema("tool1"), "debian"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, call := range fr.Calls {
		joined := call.Name + " " + strings.Join(call.Args, " ")
		if strings.Contains(joined, "apt-get update") {
			t.Fatalf("dry-run executed native package index sync: %s", joined)
		}
	}
}

// A dry run must not claim a native package does not exist when it only
// probed a cache that the real install would sync first.
func TestExecutorDryRunQualifiesUnsyncedIndexAvailability(t *testing.T) {
	tests := []struct {
		name   string
		dryRun bool
		want   string
		reject string
	}{
		{"dry run names the unsynced index", true, "current package index", "repo/index"},
		{"real install keeps the repo/index reason", false, "repo/index", "current package index"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &availabilityMockAdapter{
				testMockAdapter: testMockAdapter{
					kindValue: "native",
					checkFunc: func(string) bool { return false },
				},
				checkAvailableFunc: func(string) bool { return false },
			}
			ex := New()
			WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
			WithAdapters(adapter)(ex)
			if tc.dryRun {
				WithDryRun()(ex)
			}

			report, err := ex.Execute(context.Background(), mockSchema("tool1"), "debian")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if report.Skipped != 1 || len(report.Tools) != 1 || len(report.Tools[0].Methods) != 1 {
				t.Fatalf("expected one skipped candidate, got %+v", report)
			}
			got := report.Tools[0].Methods[0].Error
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.reject) {
				t.Fatalf("reason = %q, want %q without %q", got, tc.want, tc.reject)
			}
		})
	}
}

func TestArchMissingIndexStopsFallback(t *testing.T) {
	for _, tc := range []struct {
		name, stderr string
		wantFallback bool
	}{
		{"missing index", "warning: database file for 'core' does not exist (use '-Sy' to download)\nerror: package '__depengine_index_probe__' was not found", false},
		{"package absent from synced index", "error: package '__depengine_index_probe__' was not found", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nativeAdapter := &availabilityMockAdapter{
				testMockAdapter:    testMockAdapter{kindValue: "native", checkFunc: func(string) bool { return false }},
				checkAvailableFunc: func(string) bool { return false },
			}
			fallback := false
			cargo := &testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error {
				fallback = true
				return nil
			}}
			ex := New()
			WithRunner(&run.FakeRunner{Stderr: tc.stderr, ExitCode: 1})(ex)
			WithDefaultMethodOrder([]string{"native", "cargo"})(ex)
			WithAdapters(nativeAdapter, cargo)(ex)
			tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "demo"}},
				{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
			}}
			result := &ToolResult{Tool: tool.Name}
			ctx := context.Background()
			ex.tryMethods(ctx, ex.newRunContext(ctx, nil, "arch"), tool, result, time.Now())
			if fallback != tc.wantFallback {
				t.Fatalf("fallback = %v, want %v; result: %+v", fallback, tc.wantFallback, result)
			}
			if !tc.wantFallback {
				if len(result.Methods) == 0 || !strings.Contains(result.Methods[0].Error, "pacman -Syu") {
					t.Fatalf("missing recovery instruction: %+v", result)
				}
				attempts := ex.ExplainTool(ctx, tool, "arch")
				if len(attempts) != 1 || attempts[0].Status != "failed" || !strings.Contains(attempts[0].Error, "pacman -Syu") {
					t.Fatalf("explain did not stop on missing index: %+v", attempts)
				}
				if _, err := ex.ResolveLockCandidate(ctx, tool, "arch"); err == nil || !strings.Contains(err.Error(), "pacman -Syu") {
					t.Fatalf("lock resolution error = %v, want recovery instruction", err)
				}
			}
		})
	}
}

func TestExecutorPostInstall(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	WithAllowArbitraryCode()(ex)
	fr := &run.FakeRunner{ExitCode: 0}
	WithRunner(fr)(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PostInstall = []config.Hook{{Run: []string{"echo", "done"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success, got %d", report.Success)
	}
	last := fr.Calls[len(fr.Calls)-1]
	if last.Name != "echo" || len(last.Args) != 1 || last.Args[0] != "done" {
		t.Fatalf("expected direct argv execution, got %+v", fr.Calls)
	}
}

func TestExecutorRunsOnlyMatchingPostInstallHooks(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}
	fr := &run.FakeRunner{ExitCode: 0}
	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(fr)(ex)
	WithAdapters(mock)(ex)
	WithFacts(&platform.Facts{OS: "windows", TargetFamily: "windows"})(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PostInstall = []config.Hook{{
		Run:  []string{"fc-cache", "-fv"},
		When: &config.Condition{TargetFamily: []string{"unix"}},
	}, {
		Run:  []string{"pwsh.exe", "-Command", "Write-Output windows"},
		When: &config.Condition{TargetFamily: []string{"windows"}},
	}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success, got %d", report.Success)
	}
	for _, call := range fr.Calls {
		if call.Name == "fc-cache" {
			t.Errorf("Unix hook should be skipped on Windows facts, but ran: %+v", call)
		}
	}
	last := fr.Calls[len(fr.Calls)-1]
	if last.Name != "pwsh.exe" || len(last.Args) != 2 || last.Args[1] != "Write-Output windows" {
		t.Fatalf("expected matching Windows hook, got %+v", fr.Calls)
	}
}

func TestExecutorTopologicalOrder(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("a", "b", "c")
	s.Tools["a"].Requires = []string{"b"}
	s.Tools["b"].Requires = []string{"c"}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 3 {
		t.Fatalf("expected all 3 success, got %d", report.Success)
	}
	toolOrder := make([]string, len(report.Tools))
	for i, tr := range report.Tools {
		toolOrder[i] = tr.Tool
	}
	order := strings.Join(toolOrder, ",")
	if !strings.Contains(order, "c") {
		t.Fatalf("c should be first, got order: %s", order)
	}
}

func TestParseSortField(t *testing.T) {
	tests := []struct {
		input string
		want  SortField
		ok    bool
	}{
		{"name", SortByName, true},
		{"status", SortByStatus, true},
		{"method", SortByMethod, true},
		{"", SortField(""), false},
		{"invalid", SortField(""), false},
		{"NAME", SortField(""), false},
	}
	for _, tc := range tests {
		got, ok := ParseSortField(tc.input)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseSortField(%q) = (%q, %v), want (%q, %v)", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSortByName(t *testing.T) {
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "zsh"},
			{Tool: "bat"},
			{Tool: "fd"},
			{Tool: "lazygit"},
		},
	}
	r.SortBy(SortByName)
	got := names(r)
	want := []string{"bat", "fd", "lazygit", "zsh"}
	if !equal(got, want) {
		t.Fatalf("SortByName = %v, want %v", got, want)
	}
}

func TestSortByNameCaseInsensitive(t *testing.T) {
	// DepartureMono (uppercase D) must NOT sort before aichat (lowercase a).
	// Case-insensitive comparison: aichat < bat < DepartureMono < zsh.
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "DepartureMono"},
			{Tool: "aichat"},
			{Tool: "zsh"},
			{Tool: "bat"},
		},
	}
	r.SortBy(SortByName)
	got := names(r)
	want := []string{"aichat", "bat", "DepartureMono", "zsh"}
	if !equal(got, want) {
		t.Fatalf("SortByName case-insensitive = %v, want %v", got, want)
	}
}

func TestSortByStatus(t *testing.T) {
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "e", Status: StatusFailed},
			{Tool: "d", Status: StatusSkippedUnavailable},
			{Tool: "c", Status: StatusAlready},
			{Tool: "b", Status: StatusWouldInstall},
			{Tool: "a", Status: StatusInstalled},
		},
	}
	r.SortBy(SortByStatus)
	got := names(r)
	// Expected priority: WouldInstall(0) → Installed(1) → Already(2) → Failed(3) → SkippedUnavailable(5)
	want := []string{"b", "a", "c", "e", "d"}
	if !equal(got, want) {
		t.Fatalf("SortByStatus = %v, want %v", got, want)
	}
}

func TestSortByMethod(t *testing.T) {
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "c", Method: "http"},
			{Tool: "a", Method: "cargo"},
			{Tool: "d", Method: "native"},
			{Tool: "b", Method: "go"},
			{Tool: "e", Method: ""}, // sem método → último
		},
	}
	r.SortBy(SortByMethod)
	got := names(r)
	// Ordem alfabética: cargo < go < http < native, vazio no final
	want := []string{"a", "b", "c", "d", "e"}
	if !equal(got, want) {
		t.Fatalf("SortByMethod = %v, want %v", got, want)
	}
}

func TestSortByStable(t *testing.T) {
	// Stable sort: same-key items keep original relative order.
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "b", Method: "a"},
			{Tool: "c", Method: "a"},
			{Tool: "a", Method: "a"},
		},
	}
	r.SortBy(SortByMethod)
	got := names(r)
	want := []string{"b", "c", "a"} // método igual → ordem original
	if !equal(got, want) {
		t.Fatalf("SortByMethod stable = %v, want %v", got, want)
	}
}

func TestSortByEmptyDoesNothing(t *testing.T) {
	// Empty SortField should be a no-op.
	r := &ExecReport{
		Tools: []ToolResult{
			{Tool: "zsh"},
			{Tool: "bat"},
		},
	}
	original := names(r)
	r.SortBy(SortField(""))
	got := names(r)
	if !equal(got, original) {
		t.Fatalf("empty SortBy modified Tools: %v → %v", original, got)
	}
}

// names extracts tool names from a report for test assertions.
func names(r *ExecReport) []string {
	out := make([]string, len(r.Tools))
	for i, tr := range r.Tools {
		out[i] = tr.Tool
	}
	return out
}

// equal reports whether two string slices are equal.
func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestExecutorSortByPipeline(t *testing.T) {
	// Verify that WithSortBy produces a sorted report.
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	WithSortBy(SortByName)(ex)

	s := mockSchema("zsh", "bat", "fd", "lazygit")
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := names(report)
	want := []string{"bat", "fd", "lazygit", "zsh"}
	if !equal(got, want) {
		t.Fatalf("WithSortBy(SortByName) produced %v, want %v", got, want)
	}
}

func TestExecutorReportFormatting(t *testing.T) {
	report := &ExecReport{
		Tools: []ToolResult{
			{Tool: "zsh", Status: StatusInstalled, Method: "native"},
			{Tool: "bat", Status: StatusAlready, Method: "native"},
			{Tool: "lazygit", Status: StatusFailed, Method: "cargo", Error: "timeout"},
		},
		Success: 1,
		Failed:  1,
		Already: 1,
	}
	summary := report.Summary()
	if !strings.Contains(summary, "1 installed") {
		t.Fatalf("summary should mention installed count: %s", summary)
	}
	if !strings.Contains(summary, "1 failed") {
		t.Fatalf("summary should mention failed count: %s", summary)
	}
	detail := report.Detail()
	if !strings.Contains(detail, "zsh") {
		t.Fatalf("detail should contain tool name: %s", detail)
	}
	json := report.JSON()
	if !strings.Contains(json, `"summary"`) {
		t.Fatalf("JSON should contain summary field: %s", json)
	}
}

func TestExecutorParallelExecution(t *testing.T) {
	installCh := make(chan string, 3)

	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc: func(name string) error {
			installCh <- name
			return nil
		},
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	WithMaxJobs(3)(ex)

	s := mockSchema("a", "b", "c")
	report, err := ex.Execute(context.Background(), s, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 3 {
		t.Fatalf("expected 3 successes, got %d", report.Success)
	}
	close(installCh)

	var installed []string
	for name := range installCh {
		installed = append(installed, name)
	}
	if len(installed) != 3 {
		t.Fatalf("expected 3 installs, got %d: %v", len(installed), installed)
	}
}

// TestExecutorParallelSerializesSameManager proves the parallel path does not
// run two installs for one package manager at the same time. Before the
// manager lock, three native tools on one level called the adapter
// concurrently and contended on the manager's own lock.
func TestExecutorParallelSerializesSameManager(t *testing.T) {
	var active, maxActive atomic.Int32
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc: func(string) error {
			current := active.Add(1)
			for {
				observed := maxActive.Load()
				if current <= observed || maxActive.CompareAndSwap(observed, current) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			active.Add(-1)
			return nil
		},
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	WithMaxJobs(3)(ex)

	report, err := ex.Execute(context.Background(), mockSchema("a", "b", "c"), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 3 {
		t.Fatalf("expected 3 successes, got %d", report.Success)
	}
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent installs for one manager = %d, want 1", got)
	}
}

type concurrentOutputProbe struct {
	active  atomic.Int32
	overlap atomic.Bool
}

func (p *concurrentOutputProbe) Write(data []byte) (int, error) {
	if p.active.Add(1) != 1 {
		p.overlap.Store(true)
	}
	time.Sleep(time.Millisecond)
	p.active.Add(-1)
	return len(data), nil
}

func TestExecutorParallelOutputIsSerializedAndAttributed(t *testing.T) {
	var probe concurrentOutputProbe
	ex := New()
	WithOutput(&probe)(ex)

	const writers = 24
	start := make(chan struct{})
	var done sync.WaitGroup
	done.Add(writers)
	for i := 0; i < writers; i++ {
		go func(i int) {
			defer done.Done()
			<-start
			ex.outputf("worker-%d: progress\n", i)
		}(i)
	}
	close(start)
	done.Wait()
	if probe.overlap.Load() {
		t.Fatal("concurrent outputf calls overlapped writes to the configured writer")
	}

	var output bytes.Buffer
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}
	parallel := New()
	WithRunner(&run.FakeRunner{ExitCode: 0, Delay: time.Millisecond})(parallel)
	WithAdapters(mock)(parallel)
	WithMaxJobs(3)(parallel)
	WithAllowArbitraryCode()(parallel)
	WithDryRun()(parallel)
	WithOutput(&output)(parallel)
	schema := mockSchema("alpha", "beta", "gamma")
	for name, tool := range schema.Tools {
		tool.PreInstall = []config.Hook{{Run: []string{"echo", "preparing"}}}
		tool.Methods[0].Sources = []config.Source{{Kind: "brew-tap", Name: "controlled/" + name}}
	}
	report, err := parallel.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("parallel Execute() error = %v", err)
	}
	if report.WouldInstall != 3 {
		t.Fatalf("parallel planned installs = %d, want 3", report.WouldInstall)
	}
	got := output.String()
	for _, name := range []string{"alpha", "beta", "gamma"} {
		if !hasAttributedOutputLine(got, name, "pre-install", "would run") {
			t.Errorf("parallel hook output missing tool and phase attribution for %q:\n%s", name, got)
		}
		if !hasAttributedOutputLine(got, name, "prepare", "brew-tap", "controlled/"+name) {
			t.Errorf("parallel source output missing tool attribution for %q:\n%s", name, got)
		}
	}
	if len(report.Tools) != 3 || report.Tools[0].Tool != "alpha" || report.Tools[1].Tool != "beta" || report.Tools[2].Tool != "gamma" {
		t.Fatalf("final report order = %#v, want alpha, beta, gamma", report.Tools)
	}
}

func TestExecutorParallelSequentialDefault(t *testing.T) {
	// WithMaxJobs(1) produces the same sequential behavior as the default.
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
	}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	WithMaxJobs(1)(ex)

	s := mockSchema("a", "b", "c")
	report, err := ex.Execute(context.Background(), s, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 3 {
		t.Fatalf("expected 3 successes, got %d", report.Success)
	}
}

func TestExecutorPreInstallSuccess(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"echo", "preparing"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success, got %d", report.Success)
	}
	if report.Tools[0].PreinstallDone != true {
		t.Fatal("expected PreinstallDone to be true")
	}
}

func TestExecutorPreInstallDoesNotRunForAlreadySatisfiedCandidate(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return true },
	}
	fake := &run.FakeRunner{ExitCode: 0}
	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(fake)(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"echo", "preparing"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusAlready {
		t.Fatalf("result = %+v, want already installed", report.Tools)
	}
	if report.Tools[0].PreinstallDone {
		t.Fatal("pre-install must not be marked done for an already-satisfied candidate")
	}
	for _, call := range fake.Calls {
		if call.Name == "echo" {
			t.Fatalf("pre-install ran for an already-satisfied candidate: %+v", fake.Calls)
		}
	}
}

func TestExecutorPreInstallDoesNotRunForUnavailableCandidate(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return false },
	}
	fake := &run.FakeRunner{ExitCode: 0}
	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(fake)(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"echo", "preparing"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusSkippedUnavailable {
		t.Fatalf("result = %+v, want unavailable candidate", report.Tools)
	}
	if report.Tools[0].PreinstallDone {
		t.Fatal("pre-install must not be marked done for an unavailable candidate")
	}
	for _, call := range fake.Calls {
		if call.Name == "echo" {
			t.Fatalf("pre-install ran for an unavailable candidate: %+v", fake.Calls)
		}
	}
}

func TestExecutorPreInstallFailure(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	WithAllowArbitraryCode()(ex)
	// Pre-install fails with exit code 1.
	WithRunner(&run.FakeRunner{ExitCode: 1})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"echo", "preparing"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 0 {
		t.Fatalf("expected 0 success (pre-install failed), got %d", report.Success)
	}
	if report.Failed != 1 {
		t.Fatalf("expected 1 failed, got %d", report.Failed)
	}
	if report.Tools[0].PreinstallDone != false {
		t.Fatal("expected PreinstallDone to be false")
	}
}

func TestExecutorBlocksDangerous(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	ex := New()
	// No WithAllowArbitraryCode — should be blocked.
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PostInstall = []config.Hook{{Run: []string{"echo", "dangerous"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 0 {
		t.Fatalf("expected 0 success (blocked by dangerous check), got %d", report.Success)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("expected 1 tool result, got %d", len(report.Tools))
	}
	if report.Tools[0].Status != StatusFailed {
		t.Fatalf("expected StatusFailed, got %v", report.Tools[0].Status)
	}
	if report.Failed != 1 || report.Skipped != 0 || report.Already != 0 || report.WouldInstall != 0 {
		t.Fatalf("security-block counters = failed:%d skipped:%d already:%d would:%d", report.Failed, report.Skipped, report.Already, report.WouldInstall)
	}
	if report.Success+report.Failed+report.Skipped+report.Already+report.WouldInstall != len(report.Tools) {
		t.Fatalf("terminal counters do not match tool results: report=%+v", report)
	}
}

func TestHasDangerousMethodUsesCommandFieldSemantics(t *testing.T) {
	ex := &Executor{}

	commandFields := 0
	forms := []struct {
		name  string
		value any
	}{
		{name: "shell-string", value: "make install"},
		{name: "argv-table", value: map[string]any{"run": []any{"make", "install"}}},
		{name: "command-list", value: []any{map[string]any{"run": []any{"make"}}}},
	}

	for _, contract := range methodkind.Contracts {
		for fieldName, field := range contract.Fields {
			if field.Type != methodkind.Command {
				continue
			}
			commandFields++
			for _, form := range forms {
				t.Run(contract.Kind+"/"+fieldName+"/"+form.name, func(t *testing.T) {
					tool := &config.Tool{
						Name: "test",
						Methods: []*config.MethodCandidate{{
							Kind:   contract.Kind,
							Config: map[string]any{fieldName: form.value},
						}},
					}
					rc := ex.newRunContext(context.Background(), &config.Schema{}, "")
					if !ex.hasDangerousMethod(rc, tool) {
						t.Fatalf("%s.%s must require --allow-arbitrary-code", contract.Kind, fieldName)
					}
				})
			}
		}
	}
	if commandFields == 0 {
		t.Fatal("method contracts declare no command-bearing fields; test would be vacuous")
	}

	tool := &config.Tool{Name: "safe", Methods: []*config.MethodCandidate{{Kind: "aur", Config: map[string]any{"pkg": "foo"}}}}
	if ex.hasDangerousMethod(ex.newRunContext(context.Background(), &config.Schema{}, ""), tool) {
		t.Error("non-command method fields must not be classified as arbitrary code")
	}
}

func TestHasArbitraryCodeCoversHooks(t *testing.T) {
	ex := &Executor{}
	for _, tc := range []struct {
		name string
		tool *config.Tool
	}{
		{name: "pre-install", tool: &config.Tool{Name: "x", PreInstall: []config.Hook{{Run: []string{"echo", "pre"}}}}},
		{name: "post-install", tool: &config.Tool{Name: "x", PostInstall: []config.Hook{{Run: []string{"echo", "post"}}}}},
		{name: "structured-build", tool: &config.Tool{Name: "x", Methods: []*config.MethodCandidate{{Kind: "git", Config: map[string]any{"build": map[string]any{"run": []any{"make"}}}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := ex.newRunContext(context.Background(), &config.Schema{}, "")
			if !ex.hasArbitraryCode(rc, tc.tool) {
				t.Fatal("expected arbitrary-code surface to be gated")
			}
		})
	}
}

func TestExecutorBlocksStructuredBuildWithoutPermission(t *testing.T) {
	installed := false
	gitAdapter := &testMockAdapter{
		kindValue:     "git",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return false },
		installFunc: func(string) error {
			installed = true
			return nil
		},
	}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(gitAdapter)(ex)

	s := &config.Schema{Tools: map[string]*config.Tool{
		"tool": {
			Name: "tool",
			Methods: []*config.MethodCandidate{{
				Kind: "git",
				Config: map[string]any{
					"url":   "https://example.invalid/tool.git",
					"build": map[string]any{"run": []any{"make"}},
				},
			}},
		},
	}}

	report, err := ex.Execute(context.Background(), s, "")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if installed {
		t.Fatal("structured build bypassed --allow-arbitrary-code gate")
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("blocked result = %+v", report.Tools)
	}
}

func TestLookupAdapter(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "test-adapter",
		availableFunc: func() bool { return true },
	}

	// Per-instance registry: no global save/restore needed.
	ex := New()
	WithAdapters(mock)(ex)

	// Look up a registered adapter.
	got := ex.LookupAdapter("test-adapter")
	if got == nil {
		t.Fatal("LookupAdapter returned nil for registered adapter")
	}
	if got.Kind() != "test-adapter" {
		t.Fatalf("LookupAdapter returned kind %q, want %q", got.Kind(), "test-adapter")
	}

	// Look up an unregistered kind returns nil.
	if unreg := ex.LookupAdapter("nope"); unreg != nil {
		t.Fatalf("LookupAdapter for unregistered kind should be nil, got %v", unreg)
	}
}
func TestExecutorPreAndPostInstall(t *testing.T) {
	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	fake := &run.FakeRunner{ExitCode: 0}
	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(fake)(ex)
	WithAdapters(mock)(ex)

	s := mockSchema("tool1")
	s.Tools["tool1"].PreInstall = []config.Hook{{Run: []string{"sh", "-c", "echo pre"}}}
	s.Tools["tool1"].PostInstall = []config.Hook{{Run: []string{"sh", "-c", "echo post"}}}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success, got %d", report.Success)
	}
	if !report.Tools[0].PreinstallDone {
		t.Fatal("expected PreinstallDone to be true")
	}
	if !report.Tools[0].PostinstallDone {
		t.Fatal("expected PostinstallDone to be true")
	}

	// Verify the runner was called: pre-install first, then install (not recorded by FakeRunner
	// since adapters use their own runner), then post-install.
	if len(fake.Calls) < 2 {
		t.Fatalf("expected at least 2 FakeRunner calls (pre + post), got %d", len(fake.Calls))
	}
	if fake.Calls[0].Name != "sh" || len(fake.Calls[0].Args) < 2 || fake.Calls[0].Args[1] != "echo pre" {
		t.Fatalf("expected first call 'sh -c echo pre', got %v", fake.Calls[0])
	}
	last := fake.Calls[len(fake.Calls)-1]
	if last.Name != "sh" || len(last.Args) < 2 || last.Args[1] != "echo post" {
		t.Fatalf("expected last call 'sh -c echo post', got %v", last)
	}
}

func TestWriteState(t *testing.T) {
	// Use a temp dir so state locking/writing is isolated.
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		stateful:      true,
		installFunc:   func(string) error { return nil },
	}

	fake := &run.FakeRunner{ExitCode: 0}
	ex := New()
	WithRunner(fake)(ex)
	WithAdapters(mock)(ex)
	WithSchemaInfo("/test/schema.yaml", time.Now())(ex)

	s := mockSchema("tool1")
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Success != 1 {
		t.Fatalf("expected 1 success, got %d", report.Success)
	}

	// Execute already calls writeState — verify the state file exists.
	statePath := filepath.Join(dir, "depengine", "state.json")
	if _, err := os.Stat(statePath); os.IsNotExist(err) {
		t.Fatal("state file was not written by writeState")
	}

	// Verify the state content is well-formed.
	data, err := os.ReadFile(statePath) // #nosec G304 -- fixture-controlled path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatalf("failed to read state file: %v", err)
	}
	var st state.State
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("failed to parse state file: %v", err)
	}
	if st.Version != state.CurrentVersion {
		t.Errorf("expected state version %d, got %d", state.CurrentVersion, st.Version)
	}
	if st.SchemaPath != "/test/schema.yaml" {
		t.Errorf("expected schema path /test/schema.yaml, got %s", st.SchemaPath)
	}
	ts, ok := st.Tools["tool1"]
	if !ok {
		t.Fatal("tool1 not found in state tools")
	}
	if ts.Method != "native" {
		t.Errorf("expected method native, got %s", ts.Method)
	}
}

func TestWriteStatePreservesInstalledMetadataWhenAlreadySatisfied(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	const installedAt = "2024-02-03T04:05:06Z"
	initial := &state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"tool1": {
				Method:          "native",
				MethodKind:      "native",
				InstalledAt:     installedAt,
				PostinstallDone: true,
				DefinitionHash:  "old-definition",
				Config:          map[string]any{"pkg": "tool1"},
			},
		},
	}
	if err := state.Save(initial); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	mock := &testMockAdapter{
		kindValue:     "native",
		availableFunc: func() bool { return true },
		checkFunc:     func(string) bool { return true },
	}
	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(mock)(ex)
	WithSchemaInfo("/test/schema.toml", time.Now())(ex)

	s := mockSchema("tool1")
	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusAlready {
		t.Fatalf("report = %+v, want already-satisfied tool", report.Tools)
	}

	got, err := state.Load()
	if err != nil {
		t.Fatalf("reload state: %v", err)
	}
	toolState := got.Tools["tool1"]
	if toolState.InstalledAt != installedAt {
		t.Fatalf("InstalledAt = %q, want preserved %q", toolState.InstalledAt, installedAt)
	}
	if !toolState.PostinstallDone {
		t.Fatal("PostinstallDone was cleared for an already-satisfied tool")
	}
	if toolState.DefinitionHash != state.DefinitionHash(s.Tools["tool1"]) {
		t.Fatalf("DefinitionHash = %q, want current definition hash", toolState.DefinitionHash)
	}
}

func TestFormatToolResult(t *testing.T) {
	tests := []struct {
		name   string
		status StatusEnum
		method string
		errMsg string
		want   []string // substrings the output must contain
	}{
		{name: "installed", status: StatusInstalled, method: "cargo", want: []string{"✓", "installed via cargo"}},
		{name: "already", status: StatusAlready, method: "native", want: []string{"✓", "already installed (native)"}},
		{name: "skipped_when", status: StatusSkippedWhen, want: []string{"–", "skipped", "when condition"}},
		{name: "skipped_unavailable", status: StatusSkippedUnavailable, want: []string{"–", "skipped", "no method available"}},
		{name: "would_install", status: StatusWouldInstall, method: "pip", want: []string{"→", "would install via pip (dry-run)"}},
		{name: "failed", status: StatusFailed, errMsg: "exit 1", want: []string{"✗", "failed (exit 1)"}},
		{name: "unknown_status", status: StatusEnum(99), want: []string{"?", "99"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := formatToolResult("git", tt.status, tt.method, tt.errMsg)
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("formatToolResult(%q, %v, %q, %q) = %q, want substring %q", "git", tt.status, tt.method, tt.errMsg, out, want)
				}
			}
		})
	}
}

func TestExecutionClosureFiltersRequiresWhenBeforeDependencyOnlyTraversal(t *testing.T) {
	adapter := &testMockAdapter{kindValue: "mock"}
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"mock"}},
		Tools: map[string]*config.Tool{
			"helper": {
				Name:           "helper",
				DependencyOnly: true,
				Methods:        []*config.MethodCandidate{{Kind: "mock"}},
			},
			"root": {
				Name:         "root",
				Requires:     []string{"helper"},
				RequiresWhen: map[string]*config.Condition{"helper": {OS: []string{"windows"}}},
				Methods:      []*config.MethodCandidate{{Kind: "mock"}},
			},
		},
	}

	ex := New()
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "linux"})(ex)
	levels, err := ex.sortExecutionLevels(context.Background(), schema)
	if err != nil {
		t.Fatalf("sortExecutionLevels() error = %v", err)
	}
	if !reflect.DeepEqual(levels, [][]string{{"root"}}) {
		t.Fatalf("linux levels = %#v, want only root", levels)
	}
	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Tool != "root" {
		t.Fatalf("report tools = %+v, want only root", report.Tools)
	}

	ex = New()
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "windows"})(ex)
	levels, err = ex.sortExecutionLevels(context.Background(), schema)
	if err != nil {
		t.Fatalf("sortExecutionLevels() with matching gate error = %v", err)
	}
	if !reflect.DeepEqual(levels, [][]string{{"helper"}, {"root"}}) {
		t.Fatalf("windows levels = %#v, want helper then root", levels)
	}
	report, err = ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() with matching gate error = %v", err)
	}
	if len(report.Tools) != 2 || report.Tools[0].Tool != "helper" || report.Tools[1].Tool != "root" {
		t.Fatalf("matching gate report tools = %+v, want helper then root", report.Tools)
	}
}

func TestExecutionClosureKeepsDependencyReachedByAnotherEffectiveEdge(t *testing.T) {
	adapter := &testMockAdapter{kindValue: "mock"}
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"mock"}},
		Tools: map[string]*config.Tool{
			"helper": {Name: "helper", DependencyOnly: true, Methods: []*config.MethodCandidate{{Kind: "mock"}}},
			"gated": {
				Name:         "gated",
				Requires:     []string{"helper"},
				RequiresWhen: map[string]*config.Condition{"helper": {OS: []string{"windows"}}},
				Methods:      []*config.MethodCandidate{{Kind: "mock"}},
			},
			"plain": {Name: "plain", Requires: []string{"helper"}, Methods: []*config.MethodCandidate{{Kind: "mock"}}},
		},
	}

	ex := New()
	WithAdapters(adapter)(ex)
	WithFacts(&platform.Facts{OS: "linux"})(ex)
	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	seen := map[string]bool{}
	for _, tr := range report.Tools {
		seen[tr.Tool] = true
	}
	for _, name := range []string{"helper", "gated", "plain"} {
		if !seen[name] {
			t.Fatalf("effective edge closure omitted %q: %+v", name, report.Tools)
		}
	}
}

func TestCancellationReportsPlannedClosureAndPreservesPartialState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	started := make(chan string, 1)
	blocking := &blockingMockAdapter{kindValue: "cargo", block: make(chan struct{}), started: started}
	fast := statefulMockAdapter("go")
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"go", "cargo"}},
		Tools: map[string]*config.Tool{
			"done":  {Name: "done", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "done"}}}},
			"block": {Name: "block", Requires: []string{"done"}, Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "block"}}}},
			"later": {Name: "later", Requires: []string{"block"}, Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "later"}}}},
		},
	}

	ex := New()
	WithAdapters(fast, blocking)(ex)
	WithSchemaInfo("/tmp/cancelled-schema.toml", time.Now())(ex)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		report *ExecReport
		err    error
	}
	resultCh := make(chan outcome, 1)
	go func() {
		report, err := ex.Execute(ctx, schema, "")
		resultCh <- outcome{report: report, err: err}
	}()

	select {
	case got := <-started:
		if got != "block" {
			t.Fatalf("started tool = %q, want block", got)
		}
	case <-time.After(time.Second):
		t.Fatal("block tool did not start")
	}
	cancel()

	var got outcome
	select {
	case got = <-resultCh:
	case <-time.After(time.Second):
		t.Fatal("Execute did not return after cancellation")
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("Execute error = %v, want context.Canceled", got.err)
	}
	if got.report == nil {
		t.Fatal("expected a report on cancellation")
	}
	if len(got.report.Tools) != 3 || got.report.Failed != 2 {
		t.Fatalf("report = %+v, want completed and every canceled/blocked planned tool", got.report)
	}
	if got.report.Tools[0].Tool != "done" || got.report.Tools[0].Status != StatusInstalled {
		t.Fatalf("first result = %+v, want completed done tool", got.report.Tools[0])
	}
	if got.report.Tools[1].Tool != "block" || got.report.Tools[1].Status != StatusFailed || !strings.Contains(got.report.Tools[1].Error, "execution cancelled") {
		t.Fatalf("cancelled result = %+v, want block cancellation", got.report.Tools[1])
	}
	if got.report.Tools[2].Tool != "later" || got.report.Tools[2].Status != StatusFailed || !strings.Contains(got.report.Tools[2].Error, "requires failed dependency: block (execution cancelled)") {
		t.Fatalf("later result = %+v, want dependency-blocked cancellation", got.report.Tools[2])
	}
	persisted, err := state.Load()
	if err != nil {
		t.Fatalf("load state after cancellation: %v", err)
	}
	if _, ok := persisted.Tools["done"]; !ok {
		t.Fatalf("completed tool was not persisted after cancellation: %+v", persisted.Tools)
	}
	if _, ok := persisted.Tools["block"]; ok {
		t.Fatalf("cancelled tool must not be persisted as installed: %+v", persisted.Tools["block"])
	}
	if _, ok := persisted.Tools["later"]; ok {
		t.Fatalf("unscheduled tool unexpectedly persisted: %+v", persisted.Tools["later"])
	}
}

func TestParallelCancellationDoesNotStartQueuedJobs(t *testing.T) {
	started := make(chan string, 4)
	blocking := &blockingMockAdapter{kindValue: "blocker", block: make(chan struct{}), started: started}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"blocker"}}, Tools: map[string]*config.Tool{}}
	for _, name := range []string{"a", "b", "c", "d"} {
		schema.Tools[name] = &config.Tool{Name: name, Methods: []*config.MethodCandidate{{Kind: "blocker"}}}
	}

	ex := New()
	WithAdapters(blocking)(ex)
	WithMaxJobs(2)(ex)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		report *ExecReport
		err    error
	}
	resultCh := make(chan outcome, 1)
	go func() {
		report, err := ex.Execute(ctx, schema, "")
		resultCh <- outcome{report: report, err: err}
	}()

	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("parallel workers did not start")
		}
	}
	cancel()

	var got outcome
	select {
	case got = <-resultCh:
	case <-time.After(time.Second):
		t.Fatal("parallel Execute did not return after cancellation")
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("Execute error = %v, want context.Canceled", got.err)
	}
	if got.report == nil || len(got.report.Tools) != 4 || got.report.Failed != 4 {
		t.Fatalf("report = %+v, want all active and queued tools reported", got.report)
	}
	for _, result := range got.report.Tools {
		if result.Status != StatusFailed || result.Error != "execution cancelled" {
			t.Fatalf("result = %+v, want cancelled", result)
		}
	}
	if extra := len(started); extra != 0 {
		t.Fatalf("%d queued jobs started after cancellation", extra)
	}
}

type cancelAfterConcurrentStartAdapter struct {
	*testMockAdapter
	blockStarted  chan struct{}
	queuedStarted chan struct{}
	cancel        context.CancelFunc
}

func (a *cancelAfterConcurrentStartAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent != nil {
		resolved := intent.Clone()
		return &resolved, nil
	}
	resolved := plan.New(tool.Name, method.Kind, false)
	return &resolved, nil
}

func (a *cancelAfterConcurrentStartAdapter) InstallResolved(ctx context.Context, _ run.Runner, tool *config.Tool, _ *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	switch tool.Name {
	case "a-block":
		close(a.blockStarted)
		<-ctx.Done()
		return ctx.Err()
	case "b-done":
		select {
		case <-a.blockStarted:
			a.cancel()
		case <-ctx.Done():
			return ctx.Err()
		}
		a.installedMu.Lock()
		if a.installed == nil {
			a.installed = make(map[string]bool)
		}
		a.installed[tool.Name] = true
		a.installedMu.Unlock()
		return nil
	case "c-queued":
		close(a.queuedStarted)
	}
	return nil
}

func TestCancellationReportsCompletedQueuedAndLaterTools(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adapter := &cancelAfterConcurrentStartAdapter{
		testMockAdapter: statefulMockAdapter("cargo"),
		blockStarted:    make(chan struct{}),
		queuedStarted:   make(chan struct{}),
		cancel:          cancel,
	}
	ex := New()
	WithQuiet()(ex)
	WithAdapters(adapter)(ex)
	WithMaxJobs(2)(ex)
	WithSchemaInfo("/tmp/midflight-cancelled-schema.toml", time.Now())(ex)
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"cargo"}}, Tools: map[string]*config.Tool{
		"a-block":  {Name: "a-block", Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "a-block"}}}},
		"b-done":   {Name: "b-done", Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "b-done"}}}},
		"c-queued": {Name: "c-queued", Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "c-queued"}}}},
		"d-later":  {Name: "d-later", Requires: []string{"a-block"}, Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "d-later"}}}},
	}}
	type outcome struct {
		report *ExecReport
		err    error
	}
	resultCh := make(chan outcome, 1)
	go func() {
		report, err := ex.Execute(ctx, schema, "")
		resultCh <- outcome{report: report, err: err}
	}()
	var got outcome
	select {
	case got = <-resultCh:
	case <-time.After(time.Second):
		t.Fatal("Execute did not return after controlled cancellation")
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("Execute error = %v, want context.Canceled", got.err)
	}
	if got.report == nil || len(got.report.Tools) != 4 || got.report.Failed != 3 {
		t.Fatalf("report = %+v, want one completed and three cancelled/blocked planned tools", got.report)
	}
	results := make(map[string]ToolResult, len(got.report.Tools))
	for _, result := range got.report.Tools {
		results[result.Tool] = result
	}
	if result := results["b-done"]; result.Status != StatusInstalled {
		t.Fatalf("completed result = %+v, want installed", result)
	}
	if result := results["a-block"]; result.Status != StatusFailed || result.Error != "execution cancelled" {
		t.Fatalf("active result = %+v, want canceled", result)
	}
	if result := results["c-queued"]; result.Status != StatusFailed || result.Error != "execution cancelled" {
		t.Fatalf("queued result = %+v, want cancellation", result)
	}
	if result := results["d-later"]; result.Status != StatusFailed || !strings.Contains(result.Error, "requires failed dependency: a-block (") {
		t.Fatalf("later result = %+v, want dependency-blocked cancellation", result)
	}
	select {
	case <-adapter.queuedStarted:
		t.Fatal("queued tool started after cancellation")
	default:
	}
}

func TestToolTimeout(t *testing.T) {
	blocking := &blockingMockAdapter{
		kindValue: "blocker",
		block:     make(chan struct{}),
	}
	blocking.availableFunc = func() bool { return true }
	blocking.checkFunc = func(string) bool { return false }

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(blocking)(ex)
	WithToolTimeout(20 * time.Millisecond)(ex)
	WithMethodTimeout(100 * time.Millisecond)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"blocker"}},
		Tools: map[string]*config.Tool{
			"tool1": {
				Name: "tool1",
				Methods: []*config.MethodCandidate{
					{Kind: "blocker", Config: map[string]any{"pkg": "tool1"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(report.Tools))
	}
	if report.Tools[0].Status != StatusFailed {
		t.Fatalf("expected tool to fail due to timeout, got status %v", report.Tools[0].Status)
	}
	if !strings.Contains(report.Tools[0].Error, "tool timeout (20ms)") {
		t.Fatalf("timeout error = %q, want global timeout classification and duration", report.Tools[0].Error)
	}
	if strings.Contains(report.Tools[0].Error, "method timeout") {
		t.Fatalf("global timeout was also classified as method timeout: %q", report.Tools[0].Error)
	}
}

func TestMethodTimeout(t *testing.T) {
	blocking := &blockingMockAdapter{kindValue: "blocker", block: make(chan struct{})}
	blocking.availableFunc = func() bool { return true }
	blocking.checkFunc = func(string) bool { return false }

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithAdapters(blocking)(ex)
	WithToolTimeout(500 * time.Millisecond)(ex)
	WithMethodTimeout(20 * time.Millisecond)(ex)
	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"blocker"}},
		Tools: map[string]*config.Tool{
			"tool1": {Name: "tool1", Methods: []*config.MethodCandidate{{Kind: "blocker", Config: map[string]any{"pkg": "tool1"}}}},
		},
	}

	report, err := ex.Execute(context.Background(), s, "arch")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("expected one failed tool, got %+v", report.Tools)
	}
	if !strings.Contains(report.Tools[0].Error, "method timeout (20ms)") {
		t.Fatalf("timeout error = %q, want method timeout classification and duration", report.Tools[0].Error)
	}
	if strings.Contains(report.Tools[0].Error, "tool timeout") {
		t.Fatalf("method timeout was also classified as global timeout: %q", report.Tools[0].Error)
	}
}

// --- Method ordering tests ---

type orderTrackingAdapter struct {
	v2TestStub
	kindValue    string
	attemptOrder *[]string // shared slice to record attempts
}

func (m *orderTrackingAdapter) Kind() string                                      { return m.kindValue }
func (m *orderTrackingAdapter) Available(ctx context.Context, rn run.Runner) bool { return true }
func (m *orderTrackingAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	return false
}
func (m *orderTrackingAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return m.Install(ctx, rn, tool, mc)
}
func (m *orderTrackingAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	*m.attemptOrder = append(*m.attemptOrder, m.kindValue)
	return errors.Join(ErrInstallNotStarted, &installError{msg: "order tracking only"})
}

func TestExecutorReordersMethodsByExpandedOrder(t *testing.T) {
	// Set up an executor with a configured method order that includes a native
	// manager name. The executor should expand it (e.g. "apt" → "native") before
	// using it to order methods.
	var attemptOrder []string

	nativeAdapter := &orderTrackingAdapter{kindValue: "native", attemptOrder: &attemptOrder}
	cargoAdapter := &orderTrackingAdapter{kindValue: "cargo", attemptOrder: &attemptOrder}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithDefaultMethodOrder([]string{"apt", "cargo"})(ex) // "apt" will be expanded
	WithAdapters(nativeAdapter, cargoAdapter)(ex)

	s := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"apt", "cargo"}},
		Tools: map[string]*config.Tool{
			"tool1": {
				Name: "tool1",
				Methods: []*config.MethodCandidate{
					{Kind: "native", Config: map[string]any{"pkg": "tool1"}},
					{Kind: "cargo", Config: map[string]any{"pkg": "binary"}},
				},
			},
		},
	}

	// tryMethods directly
	ctx := context.Background()
	rc := ex.newRunContext(ctx, s, "debian")
	result := &ToolResult{Tool: "tool1"}
	ex.tryMethods(ctx, rc, s.Tools["tool1"], result, time.Now())

	// First method tried should be "native" (expanded from "apt"), second "cargo"
	if len(attemptOrder) < 2 {
		t.Fatalf("expected at least 2 attempts, got %d: %v", len(attemptOrder), attemptOrder)
	}
	if attemptOrder[0] != "native" {
		t.Fatalf("expected first attempt to be 'native' (expanded from 'apt'), got %q", attemptOrder[0])
	}
	if attemptOrder[1] != "cargo" {
		t.Fatalf("expected second attempt to be 'cargo', got %q", attemptOrder[1])
	}
}

func TestExplainToolRespectsExpandedOrder(t *testing.T) {
	var attemptOrder []string

	nativeAdapter := &orderTrackingAdapter{kindValue: "native", attemptOrder: &attemptOrder}
	cargoAdapter := &orderTrackingAdapter{kindValue: "cargo", attemptOrder: &attemptOrder}

	ex := New()
	WithRunner(&run.FakeRunner{ExitCode: 0})(ex)
	WithDefaultMethodOrder([]string{"cargo", "apt"})(ex) // "apt" will be expanded
	WithAdapters(nativeAdapter, cargoAdapter)(ex)

	tool := &config.Tool{
		Name: "tool1",
		Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "tool1"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "binary"}},
		},
	}

	attempts := ex.ExplainTool(context.Background(), tool, "debian")
	// The expanded order should be ["cargo", "native"] (cargo first, then apt→native)
	expectedOrder := []string{"cargo", "native"}
	if len(attempts) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(attempts))
	}
	for i, a := range attempts {
		if a.Kind != expectedOrder[i] {
			t.Fatalf("at index %d: expected kind %q, got %q; full: %+v", i, expectedOrder[i], a.Kind, attempts)
		}
	}
}

func TestExplainToolShowsMethodOnlyExclusionsAndInferredCandidates(t *testing.T) {
	nativeAdapter := &testMockAdapter{kindValue: "native"}
	cargoAdapter := &testMockAdapter{kindValue: "cargo"}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(nativeAdapter, cargoAdapter)(ex)
	WithDefaultMethodOrder([]string{"native", "cargo"})(ex)

	tool := &config.Tool{
		Name:       "demo",
		MethodOnly: []string{"cargo"},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Inferred: true, Config: map[string]any{"pkg": "demo"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
		},
	}
	attempts := ex.ExplainTool(context.Background(), tool, "unknown")
	if len(attempts) != 2 {
		t.Fatalf("attempts = %+v, want selected + disallowed candidates", attempts)
	}
	if attempts[0].Kind != "cargo" || attempts[0].Status != "would_install" {
		t.Fatalf("selected attempt = %+v, want cargo would_install", attempts[0])
	}
	if attempts[1].Kind != "native" || attempts[1].Status != "skip_policy" {
		t.Fatalf("policy attempt = %+v, want native skip_policy", attempts[1])
	}
	if !strings.Contains(attempts[1].Error, "excluded by method_only") || !strings.Contains(attempts[1].Error, "inferred candidate") {
		t.Fatalf("policy reason = %q, want policy + inferred annotations", attempts[1].Error)
	}
}

func TestExplainToolDoesNotCallAllCandidatesVirtualWhenPolicyExcludesAll(t *testing.T) {
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	tool := &config.Tool{
		Name:       "demo",
		MethodOnly: []string{"github"},
		Methods: []*config.MethodCandidate{
			{Kind: "native", Inferred: true, Config: map[string]any{"pkg": "demo"}},
		},
	}
	attempts := ex.ExplainTool(context.Background(), tool, "unknown")
	if len(attempts) != 1 || attempts[0].Status != "skip_policy" {
		t.Fatalf("attempts = %+v, want one skip_policy result", attempts)
	}
}

func TestCapabilityMismatchSkipsCandidateBeforeAdapterProbe(t *testing.T) {
	probes := 0
	adapter := &testMockAdapter{
		kindValue: "native",
		availableFunc: func() bool {
			probes++
			return true
		},
	}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapter)(ex)
	tool := &config.Tool{
		Name: "demo",
		Methods: []*config.MethodCandidate{{
			Kind:   "native",
			Config: map[string]any{"pkg": "demo", "version": "1.2.3"},
		}},
	}

	ctx := context.Background()
	rc := ex.newRunContext(ctx, nil, "")
	result := ex.executeTool(ctx, rc, tool)
	if probes != 0 {
		t.Fatalf("adapter probed %d times; capability mismatch must be rejected first", probes)
	}
	if result.Status != StatusSkippedUnavailable {
		t.Fatalf("status=%v want %v: %+v", result.Status, StatusSkippedUnavailable, result)
	}
	if len(result.Methods) != 1 || result.Methods[0].Status != "skip_capability" {
		t.Fatalf("methods=%+v want one skip_capability", result.Methods)
	}
	if !strings.Contains(result.Methods[0].Error, "exact-version") {
		t.Fatalf("missing capability reason: %q", result.Methods[0].Error)
	}
}

func TestExplainToolShowsCapabilityMismatch(t *testing.T) {
	probes := 0
	adapter := &testMockAdapter{
		kindValue: "native",
		availableFunc: func() bool {
			probes++
			return true
		},
	}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(adapter)(ex)
	tool := &config.Tool{
		Name: "demo",
		Methods: []*config.MethodCandidate{{
			Kind:   "native",
			Config: map[string]any{"pkg": "demo", "version": "1.2.3"},
		}},
	}

	attempts := ex.ExplainTool(context.Background(), tool, "unknown")
	if probes != 0 {
		t.Fatalf("adapter probed %d times; capability mismatch must be rejected first", probes)
	}
	if len(attempts) != 1 || attempts[0].Status != "skip_capability" {
		t.Fatalf("attempts=%+v want one skip_capability", attempts)
	}
	if !strings.Contains(attempts[0].Error, "exact-version") {
		t.Fatalf("missing capability reason: %q", attempts[0].Error)
	}
}

func TestExplainIntentSurfacesIdentityFieldsAndRedactsSecrets(t *testing.T) {
	method := &config.MethodCandidate{Kind: "conda", Config: map[string]any{
		"pkg":         "numpy",
		"version":     "2.1.0",
		"environment": "data",
		"channels":    []string{"conda-forge", "https://user:secret@example.test/private"},
		"build":       "py312_0",
		"ignored":     "must-not-appear",
	}}
	got := explainIntent(method)
	for key, want := range map[string]string{
		"pkg": "numpy", "version": "2.1.0", "environment": "data",
	} {
		if got[key] != want {
			t.Fatalf("intent[%q]=%q want %q; full=%v", key, got[key], want, got)
		}
	}
	if strings.Contains(got["channels"], "secret") || !strings.Contains(got["channels"], "***") {
		t.Fatalf("channels not redacted: %q", got["channels"])
	}
	if _, ok := got["ignored"]; ok {
		t.Fatalf("arbitrary config leaked into explain intent: %v", got)
	}
	if _, ok := got["build"]; ok {
		t.Fatalf("command-bearing config leaked into explain intent: %v", got)
	}
}

func TestWriteStateTracksSharedSourceOwnershipAndRefcounts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	runner := &sequenceRunner{results: []run.Result{
		{},                                 // tool-a: brew tap -> source absent
		{},                                 // tool-a: brew tap vendor/tools -> added
		{Stdout: []byte("vendor/tools\n")}, // tool-b: source already present
	}}
	adapter := &testMockAdapter{
		kindValue:   "cargo",
		stateful:    true,
		installFunc: func(string) error { return nil },
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	WithSchemaInfo("/test/schema.toml", time.Now())(ex)

	method := func() *config.MethodCandidate {
		return &config.MethodCandidate{
			Kind:    "cargo",
			Config:  map[string]any{"pkg": "demo"},
			Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}},
		}
	}
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo"}},
		Tools: map[string]*config.Tool{
			"tool-a": {Name: "tool-a", MethodOnly: []string{"cargo"}, Methods: []*config.MethodCandidate{method()}},
			"tool-b": {Name: "tool-b", MethodOnly: []string{"cargo"}, Methods: []*config.MethodCandidate{method()}},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Success != 2 {
		t.Fatalf("success = %d, want 2; tools=%+v", report.Success, report.Tools)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	identity, err := source.ResourceIdentity(config.Source{Kind: "brew-tap", Name: "vendor/tools"})
	if err != nil {
		t.Fatal(err)
	}
	want := []plan.OwnedResourceState{{
		Resource:   identity,
		Ownership:  plan.OwnershipDepengine,
		Dependents: []string{"tool-a", "tool-b"},
	}}
	if !reflect.DeepEqual(st.OwnedResources, want) {
		t.Fatalf("owned resources = %#v, want %#v", st.OwnedResources, want)
	}
}

func TestWriteStateMarksPreexistingSourceExternal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	runner := &sequenceRunner{results: []run.Result{{Stdout: []byte("vendor/tools\n")}}}
	adapter := &testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error { return nil }}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	WithSchemaInfo("/test/schema.toml", time.Now())(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo"}},
		Tools: map[string]*config.Tool{
			"tool-a": {
				Name:       "tool-a",
				MethodOnly: []string{"cargo"},
				Methods: []*config.MethodCandidate{{
					Kind: "cargo", Config: map[string]any{"pkg": "demo"},
					Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}},
				}},
			},
		},
	}

	if _, err := ex.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Ownership != plan.OwnershipExternal {
		t.Fatalf("owned resources = %#v, want one external source", st.OwnedResources)
	}
}

func TestExecutorRetainsCommittedSourcesWhenPostInstallFails(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	runner := &sequenceRunner{results: []run.Result{
		{},
		{},
		{ExitCode: 1, Stderr: []byte("hook failed")},
	}}
	adapter := &testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error { return nil }}
	ex := New()
	WithAllowArbitraryCode()(ex)
	WithRunner(runner)(ex)
	WithAdapters(adapter)(ex)
	WithSchemaInfo("/test/schema.toml", time.Now())(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"cargo"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name:        "demo",
				MethodOnly:  []string{"cargo"},
				PostInstall: []config.Hook{{Run: []string{"hook-command"}}},
				Methods: []*config.MethodCandidate{{
					Kind: "cargo", Config: map[string]any{"pkg": "demo"},
					Sources: []config.Source{{Kind: "brew-tap", Name: "vendor/tools"}},
				}},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed {
		t.Fatalf("report = %+v, want failed post-install", report.Tools)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls = %#v, want source check/add and hook only", runner.calls)
	}
	for _, call := range runner.calls {
		if call.Name == "brew" && reflect.DeepEqual(call.Args, []string{"untap", "vendor/tools"}) {
			t.Fatalf("committed install source must not be rolled back after post-install failure: %#v", runner.calls)
		}
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	toolState, ok := st.Tools["demo"]
	if !ok {
		t.Fatalf("committed install missing from state after post-install failure: %#v", st.Tools)
	}
	if toolState.PostinstallDone {
		t.Fatal("failed post-install must not be recorded as completed")
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Ownership != plan.OwnershipDepengine || !reflect.DeepEqual(st.OwnedResources[0].Dependents, []string{"demo"}) {
		t.Fatalf("source ownership = %#v, want depengine-owned by demo", st.OwnedResources)
	}
	if len(st.PreparationPlans) != 0 || len(st.PreparationJournals) != 0 {
		t.Fatalf("committed preparation remained active: plans=%#v journals=%#v", st.PreparationPlans, st.PreparationJournals)
	}
}

func TestExecutorCandidateLocalHookDoesNotRunForUnavailableCandidate(t *testing.T) {
	primary := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{kindValue: "native"},
		checkAvailableFunc: func(string) bool {
			return false
		},
	}
	fallback := &testMockAdapter{
		kindValue:   "cargo",
		stateful:    true,
		installFunc: func(string) error { return nil },
	}
	runner := &run.FakeRunner{}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, fallback)(ex)
	WithAllowArbitraryCode()(ex)

	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"native", "cargo"}},
		Tools: map[string]*config.Tool{
			"demo": {
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{
						Kind:       "native",
						Config:     map[string]any{"pkg": "demo-native"},
						PreInstall: []config.Hook{{Run: []string{"native-only-hook"}}},
					},
					{Kind: "cargo", Config: map[string]any{"pkg": "demo-cargo"}},
				},
			},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Status != StatusInstalled || report.Tools[0].MethodKind != "cargo" {
		t.Fatalf("result = %+v, want cargo fallback install", report.Tools)
	}
	for _, call := range runner.Calls {
		if call.Name == "native-only-hook" {
			t.Fatalf("candidate-local hook leaked from unavailable native candidate: calls=%#v", runner.Calls)
		}
	}
	if report.Tools[0].PreinstallDone {
		t.Fatalf("PreinstallDone = true even though the committing cargo candidate had no pre-hook: %+v", report.Tools[0])
	}
}

func TestRunLifecycleHooksExecutesOnlyConcreteTransition(t *testing.T) {
	runner := &run.FakeRunner{}
	ex := New()
	WithRunner(runner)(ex)

	resolved := plan.New("demo", "native", true)
	resolved.Hooks = []plan.LifecycleHook{
		{
			ID:         "candidate/before/0/install",
			Transition: plan.TransitionInstall,
			Timing:     plan.HookBefore,
			Operation: plan.Operation{
				Kind:          "hook",
				Effect:        plan.EffectMutation,
				Command:       []string{"install-hook"},
				ArbitraryCode: true,
			},
			FailurePolicy: plan.HookFailAbort,
		},
		{
			ID:         "candidate/before/0/upgrade",
			Transition: plan.TransitionUpgrade,
			Timing:     plan.HookBefore,
			Operation: plan.Operation{
				Kind:          "hook",
				Effect:        plan.EffectMutation,
				Command:       []string{"upgrade-hook"},
				ArbitraryCode: true,
			},
			FailurePolicy: plan.HookFailAbort,
		},
	}

	ran, err := ex.runLifecycleHooks(context.Background(), "demo", &resolved, plan.TransitionUpgrade, plan.HookBefore)
	if err != nil {
		t.Fatalf("runLifecycleHooks() error = %v", err)
	}
	if !ran {
		t.Fatal("runLifecycleHooks() ran = false, want true")
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "upgrade-hook" {
		t.Fatalf("calls = %#v, want only upgrade-hook", runner.Calls)
	}
}
func TestExecuteCanceledReportIncludesRemainingRootClosure(t *testing.T) {
	ex := New()
	WithQuiet()(ex)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	method := func() []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "http"}}
	}
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"a-dependency":      {Name: "a-dependency", DependencyOnly: true, Methods: method()},
		"b-independent":     {Name: "b-independent", Methods: method()},
		"c-root":            {Name: "c-root", Requires: []string{"a-dependency"}, Methods: method()},
		"d-when-skipped":    {Name: "d-when-skipped", Methods: []*config.MethodCandidate{{Kind: "http", When: &config.Condition{OS: []string{"__never__"}}}}},
		"unused-dependency": {Name: "unused-dependency", DependencyOnly: true, Methods: method()},
	}}

	report, err := ex.Execute(ctx, schema, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if len(report.Tools) != 4 || report.Failed != 4 {
		t.Fatalf("report = %+v, want every planned tool with method candidates reported after cancellation", report)
	}
	results := make(map[string]ToolResult, len(report.Tools))
	for _, result := range report.Tools {
		if _, duplicate := results[result.Tool]; duplicate {
			t.Fatalf("duplicate result for %q: %+v", result.Tool, report.Tools)
		}
		results[result.Tool] = result
	}
	for _, name := range []string{"a-dependency", "b-independent"} {
		result, ok := results[name]
		if !ok || result.Status != StatusFailed || result.Error != "execution cancelled" {
			t.Fatalf("result[%q] = %+v, want cancelled", name, result)
		}
	}
	whenSkipped, ok := results["d-when-skipped"]
	if !ok || whenSkipped.Status != StatusFailed || whenSkipped.Error != "execution cancelled" {
		t.Fatalf("result[d-when-skipped] = %+v, want cancellation before method when gate", whenSkipped)
	}
	root, ok := results["c-root"]
	if !ok || root.Status != StatusFailed || !strings.Contains(root.Error, "requires failed dependency: a-dependency (execution cancelled)") {
		t.Fatalf("result[c-root] = %+v, want dependency-blocked cancellation", root)
	}
	if _, included := results["unused-dependency"]; included {
		t.Fatalf("unused dependency-only tool was reported: %+v", results["unused-dependency"])
	}
}
