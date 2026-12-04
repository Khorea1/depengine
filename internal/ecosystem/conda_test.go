package ecosystem

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

func condaTool(name, pkg string) (*config.Tool, *config.MethodCandidate) {
	tool := &config.Tool{Name: name}
	mc := &config.MethodCandidate{
		Kind:   "conda",
		Config: map[string]any{"pkg": pkg},
	}
	return tool, mc
}

func installCondaAsdfSDKManCandidate(ctx context.Context, adapter interface {
	ResolvePlan(context.Context, run.Runner, *config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error)
	InstallResolved(context.Context, run.Runner, *config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan) error
}, runner run.Runner, tool *config.Tool, method *config.MethodCandidate) error {
	intent, err := planner.BuildCandidateIntent(tool, method)
	if err != nil {
		return err
	}
	resolved, err := adapter.ResolvePlan(ctx, runner, tool, method, &intent)
	if err != nil {
		return err
	}
	return adapter.InstallResolved(ctx, runner, tool, method, resolved)
}

func TestCondaAdapterV2ResolvedPlanIsAuthoritative(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("friendly", "numpy")
	mc.Config["version"] = "2.1.0"
	mc.Config["build"] = "py312_0"
	mc.Config["environment"] = "data"
	mc.Config["channels"] = []string{"z-channel", "a-channel"}
	intent := plan.New(tool.Name, adapter.Kind(), true)
	intent.Identity.Package = "numpy"
	intent.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionExact, Value: "2.1.0"}
	intent.Identity.Version = "2.1.0"
	intent.Identity.Revision = "py312_0"
	intent.Identity.Environment = &plan.EnvironmentTarget{Kind: plan.EnvironmentNamed, Value: "data"}
	intent.Sources = []plan.SourceReference{{Role: plan.SourceChannel, Name: "z-channel"}, {Role: plan.SourceChannel, Name: "a-channel"}}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatal(err)
	}
	mc.Config["pkg"] = "wrong"
	mc.Config["version"] = "9.9.9"
	mc.Config["build"] = "wrong"
	mc.Config["environment"] = "wrong"
	mc.Config["channels"] = []string{"wrong"}
	runner := &run.FakeRunner{}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatal(err)
	}
	assertCondaCall(t, runner, []string{"install", "-y", "-n", "data", "-c", "z-channel", "-c", "a-channel", "numpy=2.1.0=py312_0"})
}

func TestCondaRejectsUnenforceableSourceIdentity(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	intent := plan.New("numpy", "conda", true)
	intent.Identity.Package = "numpy"
	intent.Identity.Source = "conda-forge"
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent); err == nil {
		t.Fatal("ResolvePlan accepted an unenforceable source identity")
	}
	runner := &run.FakeRunner{}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, &intent); err == nil || len(runner.Calls) != 0 {
		t.Fatalf("InstallResolved error = %v, calls = %+v", err, runner.Calls)
	}
}

func TestCondaOldLockSourceFailsClosed(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	intent := plan.New("numpy", "conda", true)
	intent.Identity.Package = "numpy"
	intent.Sources = []plan.SourceReference{{Role: plan.SourceChannel, Name: "conda-forge"}}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	old := intent.Clone()
	old.Identity.Version = "2.1.0"
	old.Identity.Source = "conda-forge"
	doc, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{old})
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := doc.PinnedPlanFor(intent)
	if err != nil {
		t.Fatal(err)
	}
	runner := &run.FakeRunner{}
	if _, err := adapter.ResolvePlan(context.Background(), runner, tool, mc, &pinned); err == nil || len(runner.Calls) != 0 {
		t.Fatalf("old lock resolution error = %v, calls = %+v", err, runner.Calls)
	}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, &pinned); err == nil || len(runner.Calls) != 0 {
		t.Fatalf("old lock install error = %v, calls = %+v", err, runner.Calls)
	}
}

func TestCondaResolvedPrefixMatchesLifecycleTarget(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	mc.Config["prefix"] = "~/.conda/envs/data"
	intent := plan.New(tool.Name, "conda", true)
	intent.Identity.Package = "numpy"
	intent.Identity.Environment = &plan.EnvironmentTarget{Kind: plan.EnvironmentPrefix, Value: "~/.conda/envs/data"}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatal(err)
	}
	fr := &run.FakeRunner{}
	if err := adapter.InstallResolved(context.Background(), fr, tool, mc, resolved); err != nil {
		t.Fatal(err)
	}
	assertCondaCall(t, fr, []string{"install", "-y", "-p", config.ExpandHomeDir("~/.conda/envs/data"), "numpy"})
	fr = &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0"}]`}
	if version, err := adapter.InstalledVersion(context.Background(), fr, tool, mc); err != nil || version != "2.1.0" {
		t.Fatalf("InstalledVersion() = %q, %v", version, err)
	}
	assertCondaCall(t, fr, []string{"list", "--json", "-p", config.ExpandHomeDir("~/.conda/envs/data"), "numpy"})
	fr = &run.FakeRunner{}
	if err := adapter.Remove(context.Background(), fr, tool, mc); err != nil {
		t.Fatal(err)
	}
	assertCondaCall(t, fr, []string{"remove", "-y", "-p", config.ExpandHomeDir("~/.conda/envs/data"), "numpy"})
}

func TestCondaRejectsUnsupportedResolvedTarget(t *testing.T) {
	tool, mc := condaTool("numpy", "numpy")
	intent := plan.New(tool.Name, "conda", true)
	intent.Identity.Package = "numpy"
	intent.Identity.Environment = &plan.EnvironmentTarget{Kind: plan.EnvironmentProfile, Value: "tools"}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	adapter := NewCondaAdapter()
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent); err == nil {
		t.Fatal("ResolvePlan accepted unsupported profile target")
	}
	fr := &run.FakeRunner{}
	if err := adapter.InstallResolved(context.Background(), fr, tool, mc, &intent); err == nil || len(fr.Calls) != 0 {
		t.Fatalf("InstallResolved error = %v, calls = %#v", err, fr.Calls)
	}
}

func TestCondaAdapterV2ObserveExactIdentityAndErrors(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	mc.Config["prefix"] = "/envs/data"
	mc.Config["version"] = "2.0.0"
	observed, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","build":"py312_0","channel":"conda-forge"}]`}, tool, mc)
	if err != nil || observed.Presence != plan.PresencePresent || observed.Identity.Version != "2.1.0" || observed.Identity.Revision != "py312_0" || observed.Identity.Source != "conda-forge" {
		t.Fatalf("Observe() = %#v, error %v", observed, err)
	}
	wantEnvironment := &plan.EnvironmentTarget{Kind: plan.EnvironmentPrefix, Value: "/envs/data"}
	if !reflect.DeepEqual(observed.Identity.Environment, wantEnvironment) || !slices.Contains(observed.KnownFields, plan.FieldEnvironment) {
		t.Fatalf("Observe() environment = %#v fields=%#v, want queried prefix evidence", observed.Identity.Environment, observed.KnownFields)
	}
	if verification := plan.Reconcile(plan.ResolvedIdentity{Package: "numpy", Version: "2.0.0"}, observed); verification.State != plan.StateDrifted {
		t.Fatalf("Reconcile() = %+v, want exact-version drift", verification)
	}
	if _, err := adapter.Observe(context.Background(), &run.FakeRunner{ExitCode: 1}, tool, mc); err == nil {
		t.Fatal("backend failure should return an error")
	}
	broken, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: "not-json"}, tool, mc)
	if err == nil || broken.Presence != plan.PresenceBroken {
		t.Fatalf("invalid JSON = %#v, error %v; want broken with error", broken, err)
	}
	missing, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: `[]`}, tool, mc)
	if err != nil || missing.Presence != plan.PresenceAbsent {
		t.Fatalf("missing package = %#v, error %v; want absent", missing, err)
	}
}

// An unknown Conda inventory must not be interpreted as a missing package.
// Only an explicit [] means that the selected environment has no matches.
func TestCondaInvalidInventoryFailsClosed(t *testing.T) {
	ctx := context.Background()
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	for _, tc := range []struct {
		name   string
		output string
	}{
		{"null document", `null`},
		{"null element", `[null]`},
		{"missing package name", `[{}]`},
		{"invalid element after valid element", `[{"name":"numpy","version":"2.1.0"},null]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rn := &run.FakeRunner{Stdout: tc.output}
			observed, err := adapter.Observe(ctx, rn, tool, mc)
			if err == nil || observed.Presence != plan.PresenceBroken {
				t.Fatalf("Observe() = %+v, %v; want broken with error", observed, err)
			}
			if adapter.Check(ctx, &run.FakeRunner{Stdout: tc.output}, tool, mc) {
				t.Fatal("Check() must not accept an invalid inventory")
			}
			if version, err := adapter.InstalledVersion(ctx, &run.FakeRunner{Stdout: tc.output}, tool, mc); err == nil {
				t.Fatalf("InstalledVersion() = %q, nil; want error", version)
			}
		})
	}
	observed, err := adapter.Observe(ctx, &run.FakeRunner{Stdout: `[]`}, tool, mc)
	if err != nil || observed.Presence != plan.PresenceAbsent {
		t.Fatalf("valid empty inventory = %+v, %v; want absent", observed, err)
	}
}

func TestCondaIncompleteInventoryFailsClosed(t *testing.T) {
	adapter := NewCondaAdapter()
	tool, mc := condaTool("numpy", "numpy")
	for _, output := range []string{`[]`, `[{"name":"numpy","version":"2.1.0","build":"py312_0"}]`} {
		runner := &run.FakeRunner{Stdout: output, WaitErr: errors.New("incomplete output")}
		observed, err := adapter.Observe(context.Background(), runner, tool, mc)
		if err == nil || observed.Presence != plan.PresenceBroken {
			t.Fatalf("Observe(%s) = %+v, %v", output, observed, err)
		}
		if adapter.Check(context.Background(), runner, tool, mc) {
			t.Fatalf("Check accepted incomplete output %s", output)
		}
		if _, err := adapter.InstalledVersion(context.Background(), runner, tool, mc); err == nil {
			t.Fatalf("InstalledVersion accepted incomplete output %s", output)
		}
	}
}

func TestCondaObservedEnvironment(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]any
		want   *plan.EnvironmentTarget
		ok     bool
	}{
		{name: "named", config: map[string]any{"environment": "analysis"}, want: &plan.EnvironmentTarget{Kind: plan.EnvironmentNamed, Value: "analysis"}, ok: true},
		{name: "prefix", config: map[string]any{"prefix": "/envs/data"}, want: &plan.EnvironmentTarget{Kind: plan.EnvironmentPrefix, Value: "/envs/data"}, ok: true},
		{name: "default", config: map[string]any{}, ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := condaObservedEnvironment(&config.MethodCandidate{Kind: "conda", Config: tt.config})
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("condaObservedEnvironment() = %#v, %v; want %#v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestCondaAdapterV2RejectsArbitraryOperations(t *testing.T) {
	resolved := plan.New("numpy", "conda", true)
	resolved.Identity.Package = "numpy"
	resolved.Operations = []plan.Operation{{Kind: "arbitrary", Effect: plan.EffectMutation, Command: []string{"sh", "-c", "unsafe"}}}
	if err := NewCondaAdapter().InstallResolved(context.Background(), &run.FakeRunner{}, nil, nil, &resolved); err == nil {
		t.Fatal("arbitrary plan operations must be rejected")
	}
}

func TestCondaAdapterAvailable(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 0}

	a := &CondaAdapter{}
	if !a.Available(context.Background(), fr) {
		t.Fatal("expected Available=true when conda is found")
	}
}

func TestCondaAdapterAvailableMissing(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 1}

	a := &CondaAdapter{}
	if a.Available(context.Background(), fr) {
		t.Fatal("expected Available=false when conda is not found")
	}
}

func TestCondaAdapterCheck(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{Stdout: `[{"name":"python","version":"3.11.0","build":"h123_0","channel":"defaults"}]`, ExitCode: 0}

	a := &CondaAdapter{}
	tool, mc := condaTool("python", "python")
	if !a.Check(context.Background(), fr, tool, mc) {
		t.Fatal("expected Check=true when package is installed")
	}
}

func TestCondaAdapterCheckNotInstalled(t *testing.T) {
	t.Parallel()
	// Stdout doesn't contain the package name.
	fr := &run.FakeRunner{Stdout: `[]`, ExitCode: 0}

	a := &CondaAdapter{}
	tool, mc := condaTool("nodejs", "nodejs")
	if a.Check(context.Background(), fr, tool, mc) {
		t.Fatal("expected Check=false when package is not installed")
	}
}

func TestCondaAdapterCheckNoPkg(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{}

	a := &CondaAdapter{}
	tool := &config.Tool{Name: "tool"}
	mc := &config.MethodCandidate{Kind: "conda"} // no pkg
	if a.Check(context.Background(), fr, tool, mc) {
		t.Fatal("expected Check=false when no package name")
	}
}

func TestCondaAdapterInstall(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 0}

	a := &CondaAdapter{}
	tool, mc := condaTool("python", "python")
	if err := installCondaAsdfSDKManCandidate(context.Background(), a, fr, tool, mc); err != nil {
		t.Fatalf("unexpected Install error: %v", err)
	}

	if len(fr.Calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(fr.Calls))
	}
	got := fr.Calls[0]
	if got.Name != "conda" || !reflect.DeepEqual(got.Args, []string{"install", "-y", "-n", "base", "python"}) {
		t.Errorf("unexpected install call: %v", got)
	}
}

func TestCondaAdapterInstallFailure(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 1}

	a := &CondaAdapter{}
	tool, mc := condaTool("python", "python")
	if err := installCondaAsdfSDKManCandidate(context.Background(), a, fr, tool, mc); err == nil {
		t.Fatal("expected Install error, got nil")
	}
	assertCondaCall(t, fr, []string{"install", "-y", "-n", "base", "python"})
}

func TestCondaAdapterInstallNoPkg(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{}

	a := &CondaAdapter{}
	tool := &config.Tool{Name: ""} // both tool name and config are empty
	mc := &config.MethodCandidate{Kind: "conda"}
	if err := installCondaAsdfSDKManCandidate(context.Background(), a, fr, tool, mc); err == nil {
		t.Fatal("expected error for missing package name")
	}
}

func TestCondaAdapterCanRemove(t *testing.T) {
	t.Parallel()
	a := &CondaAdapter{}
	if !a.CanRemove() {
		t.Fatal("CondaAdapter should implement Remover with CanRemove=true")
	}
}

func TestCondaAdapterRemove(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 0}

	a := &CondaAdapter{}
	tool, mc := condaTool("python", "python")
	if err := a.Remove(context.Background(), fr, tool, mc); err != nil {
		t.Fatalf("unexpected Remove error: %v", err)
	}

	if len(fr.Calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(fr.Calls))
	}
	got := fr.Calls[0]
	if got.Name != "conda" || !reflect.DeepEqual(got.Args, []string{"remove", "-y", "-n", "base", "python"}) {
		t.Errorf("unexpected remove call: %v", got)
	}
}

func TestCondaAdapterRemoveFailure(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{ExitCode: 1, Stderr: "PackagesNotFoundError"}

	a := &CondaAdapter{}
	tool, mc := condaTool("python", "python")
	if err := a.Remove(context.Background(), fr, tool, mc); err == nil {
		t.Fatal("expected Remove error, got nil")
	}
}

func TestCondaAdapterRemoveNoPkg(t *testing.T) {
	t.Parallel()
	fr := &run.FakeRunner{}

	a := &CondaAdapter{}
	tool := &config.Tool{Name: ""} // both tool name and config are empty
	mc := &config.MethodCandidate{Kind: "conda"}
	if err := a.Remove(context.Background(), fr, tool, mc); err == nil {
		t.Fatal("expected error for missing package name")
	}
}

func TestCondaPkgFieldOverridesToolNameAcrossOperations(t *testing.T) {
	ctx := context.Background()
	adapter := NewCondaAdapter()
	tool, mc := condaTool("friendly-name", "actual-package")

	checkRunner := &run.FakeRunner{Stdout: `[{"name":"actual-package","version":"1.2.3","build":"py_0"}]`, ExitCode: 0}
	if !adapter.Check(ctx, checkRunner, tool, mc) {
		t.Fatal("Check should use conda.pkg instead of tool.Name")
	}
	assertCondaCall(t, checkRunner, []string{"list", "--json", "-n", "base", "actual-package"})

	installRunner := &run.FakeRunner{ExitCode: 0}
	if err := installCondaAsdfSDKManCandidate(ctx, adapter, installRunner, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertCondaCall(t, installRunner, []string{"install", "-y", "-n", "base", "actual-package"})

	removeRunner := &run.FakeRunner{ExitCode: 0}
	if err := adapter.Remove(ctx, removeRunner, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	assertCondaCall(t, removeRunner, []string{"remove", "-y", "-n", "base", "actual-package"})
}

func assertCondaCall(t *testing.T, fr *run.FakeRunner, want []string) {
	t.Helper()
	if len(fr.Calls) != 1 {
		t.Fatalf("conda calls = %d, want 1: %#v", len(fr.Calls), fr.Calls)
	}
	got := fr.Calls[0]
	if got.Name != "conda" || !reflect.DeepEqual(got.Args, want) {
		t.Fatalf("conda call = %s %#v, want conda %#v", got.Name, got.Args, want)
	}
}

func TestCondaEnvironmentTargetIsStableAcrossLifecycle(t *testing.T) {
	ctx := context.Background()
	adapter := NewCondaAdapter()
	tool := &config.Tool{Name: "python"}
	mc := &config.MethodCandidate{Kind: "conda", Config: map[string]any{
		"pkg":         "python",
		"environment": "tools",
	}}

	check := &run.FakeRunner{Stdout: `[{"name":"python","version":"3.12.1"}]`}
	if !adapter.Check(ctx, check, tool, mc) {
		t.Fatal("expected package in named environment to satisfy check")
	}
	assertCondaCall(t, check, []string{"list", "--json", "-n", "tools", "python"})

	install := &run.FakeRunner{}
	if err := installCondaAsdfSDKManCandidate(ctx, adapter, install, tool, mc); err != nil {
		t.Fatal(err)
	}
	assertCondaCall(t, install, []string{"install", "-y", "-n", "tools", "python"})

	remove := &run.FakeRunner{}
	if err := adapter.Remove(ctx, remove, tool, mc); err != nil {
		t.Fatal(err)
	}
	assertCondaCall(t, remove, []string{"remove", "-y", "-n", "tools", "python"})
}

func TestCondaPrefixVersionBuildAndChannels(t *testing.T) {
	ctx := context.Background()
	adapter := NewCondaAdapter()
	tool := &config.Tool{Name: "numpy"}
	mc := &config.MethodCandidate{Kind: "conda", Config: map[string]any{
		"pkg":      "numpy",
		"version":  "2.1.0",
		"build":    "py312_0",
		"prefix":   "~/.conda/envs/data",
		"channels": []string{"conda-forge", "defaults"},
	}}

	install := &run.FakeRunner{}
	if err := installCondaAsdfSDKManCandidate(ctx, adapter, install, tool, mc); err != nil {
		t.Fatal(err)
	}
	wantPrefix := config.ExpandHomeDir("~/.conda/envs/data")
	assertCondaCall(t, install, []string{
		"install", "-y", "-p", wantPrefix,
		"-c", "conda-forge", "-c", "defaults",
		"numpy=2.1.0=py312_0",
	})

	check := &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","build":"py312_0","channel":"conda-forge"}]`}
	if !adapter.Check(ctx, check, tool, mc) {
		t.Fatal("exact conda version/build should satisfy check")
	}
	check.Stdout = `[{"name":"numpy","version":"2.1.1","build":"py312_0","channel":"conda-forge"}]`
	if adapter.Check(ctx, check, tool, mc) {
		t.Fatal("version drift must not satisfy conda check")
	}
}

func TestCondaBuildRequiresVersionAtRuntime(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "conda", Config: map[string]any{"pkg": "numpy", "build": "py312_0"}}
	fr := &run.FakeRunner{}
	if err := installCondaAsdfSDKManCandidate(context.Background(), NewCondaAdapter(), fr, &config.Tool{Name: "numpy"}, mc); err == nil {
		t.Fatal("build without version should fail")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("invalid conda intent reached runner: %+v", fr.Calls)
	}
}

func TestCondaInstalledVersionUsesDeclaredTarget(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "conda", Config: map[string]any{"pkg": "numpy", "environment": "data"}}
	fr := &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","build":"py312_0"}]`}
	got, err := NewCondaAdapter().InstalledVersion(context.Background(), fr, &config.Tool{Name: "numpy"}, mc)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2.1.0" {
		t.Fatalf("InstalledVersion=%q want 2.1.0", got)
	}
	assertCondaCall(t, fr, []string{"list", "--json", "-n", "data", "numpy"})
}

func TestCondaCheckVerifiesDeclaredChannelWhenReported(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "conda", Config: map[string]any{
		"pkg":      "numpy",
		"channels": []string{"conda-forge"},
	}}
	adapter := NewCondaAdapter()
	tool := &config.Tool{Name: "numpy"}

	fr := &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","channel":"conda-forge"}]`}
	if !adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("matching declared channel should satisfy check")
	}

	fr = &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","channel":"defaults"}]`}
	if adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("package from undeclared channel must be reported as drift")
	}

	fr = &run.FakeRunner{Stdout: `[{"name":"numpy","version":"2.1.0","base_url":"https://conda.anaconda.org/conda-forge"}]`}
	if !adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("canonical channel URL should match named channel")
	}
}
