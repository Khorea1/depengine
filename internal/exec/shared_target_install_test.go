package exec

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

// sharedPackageAdapter models one physical package observed under a single
// installed version, independently of the logical tool name that asks for it.
type sharedPackageAdapter struct {
	kind      string
	pkg       string
	installed map[string]string // package -> observed version (may be empty)
	resolves  string            // concrete version a resolver would pin
	installs  int
	removals  int
}

func installedSharedPackage(kind, pkg, version string) *sharedPackageAdapter {
	return &sharedPackageAdapter{kind: kind, pkg: pkg, installed: map[string]string{pkg: version}}
}

func (a *sharedPackageAdapter) Kind() string { return a.kind }

func (*sharedPackageAdapter) Available(context.Context, run.Runner) bool { return true }

func (a *sharedPackageAdapter) Check(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate) bool {
	asked, _ := method.Config["pkg"].(string)
	_, present := a.installed[asked]
	return present
}

func (a *sharedPackageAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent == nil {
		return nil, errors.New("shared package adapter requires an intent")
	}
	resolved := intent.Clone()
	if a.resolves != "" {
		resolved.Identity.Version = a.resolves
	}
	return &resolved, nil
}

func (a *sharedPackageAdapter) Observe(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate) (plan.Observation, error) {
	asked, _ := method.Config["pkg"].(string)
	version, present := a.installed[asked]
	if !present {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	observation := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: asked, Version: version},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}
	if version != "" {
		observation.KnownFields = append(observation.KnownFields, plan.FieldVersion)
	}
	return observation, nil
}

func (a *sharedPackageAdapter) InstallResolved(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	a.installs++
	pkg, _ := method.Config["pkg"].(string)
	if pkg == "" && resolved != nil {
		pkg = resolved.Identity.Package
	}
	if a.installed == nil {
		a.installed = make(map[string]string)
	}
	version := ""
	if resolved != nil {
		version = resolved.Identity.Version
	}
	a.installed[pkg] = version
	return nil
}

func (a *sharedPackageAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, method *config.MethodCandidate) error {
	return a.InstallResolved(ctx, rn, tool, method, nil)
}

func (a *sharedPackageAdapter) Remove(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	a.removals++
	return nil
}

func (*sharedPackageAdapter) CanRemove() bool { return true }

func (*sharedPackageAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (*sharedPackageAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func seedTrackedInstall(t *testing.T, name string, tracked state.ToolState) {
	t.Helper()
	locked, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools[name] = tracked
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
}

// Installing a second logical tool that declares the same method kind and
// package specifier as a tracked installation would mutate the physical
// package another project already records. Presence of the shared package is
// not authorization to change it.
func TestInstallBlocksPackageDeclaredByAnotherTrackedTool(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedInstall(t, "primary", state.ToolState{
		Method: "npm", MethodKind: "npm", Version: "1.2.3",
		InstalledAt: "2026-11-22T00:00:00Z", RootRequested: true,
		Config: map[string]any{"pkg": "shared-pkg", "version": "1.2.3"},
	})

	npm := installedSharedPackage("npm", "shared-pkg", "1.2.3")
	ex := preferenceGuardExecutor(npm)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"npm"}},
		Tools: map[string]*config.Tool{"alias": {Name: "alias", Methods: []*config.MethodCandidate{
			{Kind: "npm", Config: map[string]any{"pkg": "shared-pkg", "version": "2.0.0"}},
		}}},
	}

	report, err := ex.Execute(context.Background(), schema, "linux")
	if err != nil {
		t.Fatal(err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed {
		t.Fatalf("shared physical package was mutated: %+v (installs=%d)", got, npm.installs)
	}
	if !strings.Contains(got.Error, "primary") || !strings.Contains(got.Error, "shared-pkg") {
		t.Fatalf("diagnostic must name the other tracked tool and package: %q", got.Error)
	}
	if npm.installs != 0 || npm.removals != 0 {
		t.Fatalf("installer calls = %d, removals = %d, want none", npm.installs, npm.removals)
	}
	persisted, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, adopted := persisted.Tools["alias"]; adopted {
		t.Fatalf("blocked install was recorded: %+v", persisted.Tools["alias"])
	}
	if persisted.Tools["primary"].Version != "1.2.3" {
		t.Fatalf("tracked installation changed: %+v", persisted.Tools["primary"])
	}
}

// The native batch shortcut must not install a package that another tracked
// tool records; the tool stays for the serial diagnostic instead.
func TestNativeBatchDoesNotBypassSharedPackageTarget(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedInstall(t, "primary", state.ToolState{
		Method: "native", MethodKind: "native", Version: "1.2.3",
		InstalledAt: "2026-11-22T00:00:00Z", RootRequested: true,
		Config: map[string]any{"pkg": "shared-pkg", "version": "1.2.3"},
	})

	native := &sharedPackageAdapter{kind: "native", pkg: "shared-pkg", resolves: "2.0.0"}
	ex := preferenceGuardExecutor(native)
	WithFacts(&platform.Facts{OS: "linux", DistroID: "arch", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	schema := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native"}},
		Tools: map[string]*config.Tool{
			"alias": {Name: "alias", Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "shared-pkg"}},
			}},
			"other": {Name: "other", Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "other"}},
			}},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "arch")
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]ToolResult)
	for _, r := range report.Tools {
		results[r.Tool] = r
	}
	if results["alias"].Status != StatusFailed || !strings.Contains(results["alias"].Error, "primary") {
		t.Fatalf("batch bypassed the shared-package target: %+v", results["alias"])
	}
	if results["other"].Status != StatusInstalled {
		t.Fatalf("unrelated native tool must still install: %+v", results["other"])
	}
}

// why must not present a shared-package installation as runnable.
func TestWhyExplainsSharedPackageTarget(t *testing.T) {
	npm := &sharedPackageAdapter{kind: "npm", pkg: "shared-pkg"}
	ex := preferenceGuardExecutor(npm)
	WithDefaultMethodOrder([]string{"npm"})(ex)
	tool := &config.Tool{Name: "alias", Methods: []*config.MethodCandidate{
		{Kind: "npm", Config: map[string]any{"pkg": "shared-pkg", "version": "2.0.0"}},
	}}
	tools := map[string]state.ToolState{
		"primary": {Method: "npm", MethodKind: "npm", Version: "1.2.3", Config: map[string]any{"pkg": "shared-pkg", "version": "1.2.3"}},
	}
	attempts := ex.ExplainToolWithTrackedTools(context.Background(), tool, "linux", tools)
	if len(attempts) != 1 || attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonSharedDeclaredTarget {
		t.Fatalf("why must explain the shared package target, got %+v", attempts)
	}
	if !strings.Contains(attempts[0].Error, "primary") {
		t.Fatalf("why diagnostic must name the tracked tool: %q", attempts[0].Error)
	}
}
