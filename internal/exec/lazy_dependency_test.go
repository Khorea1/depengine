package exec

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

type countingAdapter struct {
	v2TestStub
	mu        sync.Mutex
	checks    map[string]int
	installed map[string]bool
}

type plannedCountingAdapter struct{ *countingAdapter }

func (*plannedCountingAdapter) Kind() string { return "go" }

func (a *countingAdapter) Kind() string                               { return "go" }
func (a *countingAdapter) Available(context.Context, run.Runner) bool { return true }
func (a *countingAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent != nil {
		resolved := intent.Clone()
		return &resolved, nil
	}
	resolved := plan.New(tool.Name, method.Kind, false)
	return &resolved, nil
}

func (a *countingAdapter) Check(_ context.Context, _ run.Runner, tool *config.Tool, _ *config.MethodCandidate) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checks[tool.Name]++
	return a.installed[tool.Name]
}
func (a *countingAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if a.Check(ctx, rn, tool, mc) {
		return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: packageName(tool, mc)}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
	}
	return plan.Observation{Presence: plan.PresenceAbsent}, nil
}
func (a *countingAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, _ *plan.ResolvedInstallPlan) error {
	return a.Install(ctx, rn, tool, mc)
}

func (a *countingAdapter) Install(_ context.Context, _ run.Runner, tool *config.Tool, _ *config.MethodCandidate) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.installed == nil {
		a.installed = make(map[string]bool)
	}
	a.installed[tool.Name] = true
	return nil
}

func TestLazyDependencyRunsOnceUnderConcurrency(t *testing.T) {
	adapter := &plannedCountingAdapter{countingAdapter: &countingAdapter{checks: map[string]int{}}}
	method := func(requires ...string) []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "x"}, Requires: requires}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method()},
		"a":      {Name: "a", Methods: method("helper")},
		"b":      {Name: "b", Methods: method("helper")},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithDryRun()(executor)
	WithMaxJobs(2)(executor)
	if _, err := executor.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}
	if got := adapter.checks["helper"]; got != 1 {
		t.Fatalf("helper checks=%d want=1", got)
	}
}

func TestUnavailableCandidateDoesNotRunLazyDependencies(t *testing.T) {
	checks := map[string]int{}
	installs := map[string]int{}
	adapter := &availabilityMockAdapter{
		testMockAdapter: testMockAdapter{
			kindValue: "go",
			checkFunc: func(name string) bool {
				checks[name]++
				return false
			},
			installFunc: func(name string) error {
				installs[name]++
				return nil
			},
		},
		checkAvailableFunc: func(name string) bool { return name != "owner" },
	}
	method := func(requires ...string) []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/tool"}, Requires: requires}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method()},
		"owner":  {Name: "owner", Methods: method("helper")},
	}}
	executor := New()
	WithAdapters(adapter)(executor)

	report, err := executor.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Tool != "owner" || report.Tools[0].Status != StatusSkippedUnavailable {
		t.Fatalf("report=%+v, want owner skipped as unavailable", report.Tools)
	}
	if checks["helper"] != 0 || installs["helper"] != 0 {
		t.Fatalf("unavailable owner prepared lazy dependency: checks=%v installs=%v", checks, installs)
	}
}

func TestFailedCandidateRetainsLazyDependencyExplicitlyInReportAndState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	primary := &testMockAdapter{
		kindValue: "go",
		stateful:  true,
		installFunc: func(name string) error {
			if name == "owner" {
				return errors.New("primary install failed")
			}
			return nil
		},
	}
	fallback := &testMockAdapter{
		kindValue:   "http",
		stateful:    true,
		installFunc: func(string) error { return nil },
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go", "http"}}, Tools: map[string]*config.Tool{
		"helper": {
			Name:           "helper",
			DependencyOnly: true,
			Methods: []*config.MethodCandidate{{
				Kind: "go", Config: map[string]any{"pkg": "example.test/helper"},
			}},
		},
		"owner": {
			Name: "owner",
			Methods: []*config.MethodCandidate{
				{Kind: "go", Config: map[string]any{"pkg": "example.test/owner"}, Requires: []string{"helper"}},
				{Kind: "http", Config: map[string]any{"url": "https://example.test/owner"}},
			},
		},
	}}
	executor := New()
	WithAdapters(primary, fallback)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)

	report, err := executor.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	var helper, owner *ToolResult
	for i := range report.Tools {
		switch report.Tools[i].Tool {
		case "helper":
			helper = &report.Tools[i]
		case "owner":
			owner = &report.Tools[i]
		}
	}
	if helper == nil || helper.Status != StatusInstalled {
		t.Fatalf("helper result = %#v, want explicit installed lazy dependency", helper)
	}
	if owner == nil || owner.Status != StatusFailed || owner.MethodKind != "go" {
		t.Fatalf("owner result = %#v, want failure without unsafe fallback", owner)
	}
	if len(owner.Methods) < 1 || owner.Methods[0].Status != "failed" {
		t.Fatalf("owner attempts = %#v, want failed primary candidate before fallback", owner.Methods)
	}

	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Tools["helper"]; !ok {
		t.Fatalf("retained prerequisite is absent from state: %#v", st.Tools)
	}
	if _, ok := st.Tools["owner"]; ok {
		t.Fatalf("failed owner was incorrectly recorded as installed: %#v", st.Tools)
	}
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 {
		t.Fatalf("retained prerequisite ownership = %#v, want one zero-ref helper", st.OwnedResources)
	}
	got := st.OwnedResources[0]
	if got.Resource != resource || got.Ownership != plan.OwnershipDepengine || len(got.Dependents) != 0 {
		t.Fatalf("retained prerequisite ownership = %#v, want depengine-owned zero-ref %#v", got, resource)
	}
}

func TestRetryClaimsPersistedZeroRefPrerequisiteWithoutExternalReclassification(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Save(&state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"helper": {
				Method:         "go",
				MethodKind:     "go",
				InstalledAt:    time.Now().UTC().Format(time.RFC3339),
				DefinitionHash: "previous",
				Config:         map[string]any{"pkg": "example.test/helper"},
			},
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource:  resource,
			Ownership: plan.OwnershipDepengine,
		}},
		PreparationPlans:    map[string]plan.PreparationPlan{},
		PreparationJournals: map[string]plan.PreparationJournal{},
	}); err != nil {
		t.Fatal(err)
	}

	installed := map[string]bool{"helper": true}
	adapter := &testMockAdapter{
		kindValue: "go",
		stateful:  true,
		checkFunc: func(name string) bool { return installed[name] },
		installFunc: func(name string) error {
			installed[name] = true
			return nil
		},
	}
	method := func(pkg string, requires ...string) []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": pkg}, Requires: requires}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method("example.test/helper")},
		"owner":  {Name: "owner", Methods: method("example.test/owner", "helper")},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)

	if _, err := executor.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 {
		t.Fatalf("owned resources = %#v, want one helper resource", st.OwnedResources)
	}
	got := st.OwnedResources[0]
	if got.Resource != resource || got.Ownership != plan.OwnershipDepengine {
		t.Fatalf("prerequisite ownership = %#v, want retained depengine ownership", got)
	}
	if want := []string{"owner"}; !reflect.DeepEqual(got.Dependents, want) {
		t.Fatalf("dependents = %#v, want %#v", got.Dependents, want)
	}
}

func TestSuccessfulMethodRequiresClaimsSharedPrerequisiteOwnership(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	adapter := &countingAdapter{checks: map[string]int{}}
	method := func(requires ...string) []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "x"}, Requires: requires}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method()},
		"a":      {Name: "a", Methods: method("helper")},
		"b":      {Name: "b", Methods: method("helper")},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)

	report, err := executor.Execute(context.Background(), schema, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 0 {
		t.Fatalf("report = %+v, want successful owners", report.Tools)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 {
		t.Fatalf("owned resources = %#v, want one prerequisite", st.OwnedResources)
	}
	got := st.OwnedResources[0]
	if got.Resource != resource || got.Ownership != plan.OwnershipDepengine {
		t.Fatalf("prerequisite ownership = %#v, want depengine-owned %#v", got, resource)
	}
	if want := []string{"a", "b"}; !reflect.DeepEqual(got.Dependents, want) {
		t.Fatalf("prerequisite dependents = %#v, want %#v", got.Dependents, want)
	}
}

func TestPreexistingMethodPrerequisiteIsTrackedAsExternal(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	installed := map[string]bool{"helper": true}
	adapter := &testMockAdapter{
		kindValue: "go",
		stateful:  true,
		checkFunc: func(name string) bool { return installed[name] },
		installFunc: func(name string) error {
			installed[name] = true
			return nil
		},
	}
	method := func(pkg string, requires ...string) []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": pkg}, Requires: requires}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method("x")},
		"owner":  {Name: "owner", Methods: method("owner", "helper")},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)

	if _, err := executor.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Ownership != plan.OwnershipExternal {
		t.Fatalf("owned resources = %#v, want external prerequisite", st.OwnedResources)
	}
	if want := []string{"owner"}; !reflect.DeepEqual(st.OwnedResources[0].Dependents, want) {
		t.Fatalf("dependents = %#v, want %#v", st.OwnedResources[0].Dependents, want)
	}
}

func TestStaticRequiresClaimsPrerequisiteAndPersistsRootIntent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	adapter := &countingAdapter{checks: map[string]int{}}
	method := func() []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "x"}}}
	}
	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method()},
		"owner":  {Name: "owner", Requires: []string{"helper"}, Methods: method()},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)

	if _, err := executor.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}
	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Tools["helper"].RootRequested {
		t.Fatalf("helper root_requested = true, want false for dependency-only install")
	}
	if !st.Tools["owner"].RootRequested {
		t.Fatalf("owner root_requested = false, want true for root tool")
	}
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.OwnedResources) != 1 {
		t.Fatalf("owned resources = %#v, want one static prerequisite", st.OwnedResources)
	}
	got := st.OwnedResources[0]
	if got.Resource != resource || got.Ownership != plan.OwnershipDepengine {
		t.Fatalf("prerequisite ownership = %#v, want depengine-owned %#v", got, resource)
	}
	if want := []string{"owner"}; !reflect.DeepEqual(got.Dependents, want) {
		t.Fatalf("dependents = %#v, want %#v", got.Dependents, want)
	}
}

func TestRootRequestedIntentIsStickyWhenToolLaterBecomesDependencyOnly(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	adapter := &testMockAdapter{
		kindValue:   "go",
		checkFunc:   func(string) bool { return true },
		installFunc: func(string) error { return nil },
	}
	method := func() []*config.MethodCandidate {
		return []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "x"}}}
	}
	if err := state.Save(&state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"helper": {
				Method:         "go",
				MethodKind:     "go",
				InstalledAt:    time.Now().UTC().Format(time.RFC3339),
				DefinitionHash: "previous",
				RootRequested:  true,
				Config:         map[string]any{"pkg": "x"},
			},
		},
		PreparationPlans:    map[string]plan.PreparationPlan{},
		PreparationJournals: map[string]plan.PreparationJournal{},
	}); err != nil {
		t.Fatal(err)
	}

	schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go"}}, Tools: map[string]*config.Tool{
		"helper": {Name: "helper", DependencyOnly: true, Methods: method()},
		"owner":  {Name: "owner", Requires: []string{"helper"}, Methods: method()},
	}}
	executor := New()
	WithAdapters(adapter)(executor)
	WithSchemaInfo("/test/schema.toml", time.Now())(executor)
	if _, err := executor.Execute(context.Background(), schema, ""); err != nil {
		t.Fatal(err)
	}

	st, err := state.LoadFrom(state.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Tools["helper"].RootRequested {
		t.Fatalf("helper root_requested = false after dependency-only run, want sticky true")
	}
}

func TestPrerequisiteEffectControlsOwnerFallback(t *testing.T) {
	for _, edge := range []string{"direct", "transitive", "shared", "prehook", "unavailable"} {
		t.Run(edge, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			adapter := statefulMockAdapter("go")
			adapter.installFunc = func(name string) error {
				if name != "helper" {
					t.Errorf("unexpected primary install of %s", name)
				}
				return errors.New("manager failed after modifying the host")
			}
			fallback := statefulMockAdapter("pipx")
			fallback.installFunc = func(name string) error {
				if edge != "unavailable" {
					t.Errorf("unsafe fallback for %s", name)
				}
				return nil
			}
			method := func(pkg string, requires ...string) *config.MethodCandidate {
				return &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": pkg}, Requires: requires}
			}
			tools := map[string]*config.Tool{
				"helper": {Name: "helper", DependencyOnly: true, Methods: []*config.MethodCandidate{method("helper")}},
			}
			runner := &run.FakeRunner{}
			switch edge {
			case "unavailable":
				tools["helper"].Methods = []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "helper"}}}
			case "prehook":
				tools["helper"].PreInstall = []config.Hook{{Run: []string{"prehook"}}}
				runner.ExitCode = 1
			}
			dep := "helper"
			if edge == "transitive" {
				dep = "bridge"
				tools[dep] = &config.Tool{Name: dep, DependencyOnly: true, Requires: []string{"helper"}, Methods: []*config.MethodCandidate{method(dep)}}
			}
			owners := []string{"demo"}
			if edge == "shared" {
				owners = append(owners, "other")
			}
			for _, name := range owners {
				tools[name] = &config.Tool{Name: name, Methods: []*config.MethodCandidate{
					method(name, dep), {Kind: "pipx", Config: map[string]any{"pkg": name}},
				}}
			}
			ex := New()
			WithRunner(runner)(ex)
			WithAllowArbitraryCode()(ex)
			WithAdapters(adapter, fallback, &testMockAdapter{kindValue: "cargo", availableFunc: func() bool { return false }})(ex)
			WithMaxJobs(2)(ex)
			WithSchemaInfo("/test/schema.toml", time.Now())(ex)
			schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"go", "pipx"}}, Tools: tools}
			report, err := ex.Execute(context.Background(), schema, "linux")
			if err != nil {
				t.Fatal(err)
			}
			helper := recordedResult(report, "helper")
			if edge == "unavailable" {
				owner := recordedResult(report, "demo")
				if helper == nil || helper.fallbackStopped || owner == nil || owner.Status != StatusInstalled || owner.MethodKind != "pipx" {
					t.Fatalf("read-only exclusion lost fallback: %+v", report.Tools)
				}
				return
			}
			if edge == "prehook" && len(runner.Calls) != 1 {
				t.Fatalf("expected one failed hook: %+v", runner.Calls)
			}
			if helper == nil || !helper.fallbackStopped {
				t.Fatalf("expected uncertain prerequisite failure: %+v", report.Tools)
			}
			for _, name := range owners {
				result := recordedResult(report, name)
				if result == nil || result.Status != StatusFailed || len(result.Methods) != 1 || !result.fallbackStopped {
					t.Errorf("owner %s lost the prerequisite failure: %+v", name, result)
				}
			}
		})
	}
}
