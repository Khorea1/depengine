package exec

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

func canonicalInstallPlan(tool, kind string) *plan.ResolvedInstallPlan {
	resolved := plan.New(tool, kind, true)
	resolved.Identity.Package = tool
	resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	return &resolved
}

func TestNativeAdapterV2ResolvePreservesPlannerIntent(t *testing.T) {
	tests := []struct {
		name    string
		tool    *config.Tool
		method  *config.MethodCandidate
		adapter *NativeAdapter
	}{
		{"plain pkg", &config.Tool{Name: "git"}, &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "git"}}, NewNativeAdapter("debian")},
		{"planner package fallback", &config.Tool{Name: "git-tool"}, &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": ""}}, NewNativeAdapter("debian")},
		{"clan override", &config.Tool{Name: "fd"}, &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "fd", "pkg_overrides": map[string]any{"apt": "fd-find"}}}, NewNativeAdapter("debian")},
		{"override for another clan falls back to pkg", &config.Tool{Name: "fd"}, &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "fd", "pkg_overrides": map[string]any{"apt": "fd-find"}}}, NewNativeAdapter("arch")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			intent, err := planner.BuildCandidateIntent(tt.tool, tt.method)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := tt.adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tt.tool, tt.method, &intent)
			if err != nil {
				t.Fatal(err)
			}
			if err := plan.ValidateResolution(intent, *resolved); err != nil {
				t.Fatalf("ValidateResolution() error = %v; resolved = %#v", err, resolved)
			}
		})
	}
}

// ResolvePlan must expose the exact native argv as a non-executable preview and
// report its elevation decision, without turning the operation into arbitrary
// code.
func TestNativeAdapterV2ResolvePreviewsInstallCommand(t *testing.T) {
	tool := &config.Tool{Name: "jq"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "jq"}}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := NewNativeAdapter("debian").ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if len(resolved.Operations) != 1 {
		t.Fatalf("operations = %d, want 1", len(resolved.Operations))
	}
	op := resolved.Operations[0]
	want := native.BuildInstallCmd("debian", "jq")
	if !reflect.DeepEqual(op.Preview, want) {
		t.Fatalf("preview = %v, want %v", op.Preview, want)
	}
	if op.Command != nil || op.ArbitraryCode {
		t.Fatalf("preview leaked into executable intent: %+v", op)
	}
	if op.Elevation != plan.ElevationRequired {
		t.Fatalf("elevation = %q, want required for apt", op.Elevation)
	}
	lines := operationPreviewLines(resolved)
	if len(lines) != 1 || !strings.Contains(lines[0], "elevation: required") {
		t.Fatalf("preview lines = %v, want one line with elevation", lines)
	}
}

func TestOperationPreviewReportsUnknowns(t *testing.T) {
	resolved := plan.New("demo", "custom", true)
	resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation, ArbitraryCode: true}}
	lines := operationPreviewLines(&resolved)
	if len(lines) != 1 || !strings.Contains(lines[0], "command unknown") ||
		!strings.Contains(lines[0], "elevation: unknown") || !strings.Contains(lines[0], "arbitrary code") {
		t.Fatalf("preview omitted unknowns or arbitrary code: %v", lines)
	}
}

func TestNativeByManagerAdapterV2ResolveUsesPlannerPackageFallback(t *testing.T) {
	tool := &config.Tool{Name: "demo"}
	method := &config.MethodCandidate{Kind: "apt", Config: map[string]any{}}
	intent, err := planner.BuildCandidateIntent(tool, method)
	if err != nil {
		t.Fatal(err)
	}
	if intent.Identity.Package != tool.Name {
		t.Fatalf("planner package = %q, want tool name %q", intent.Identity.Package, tool.Name)
	}

	adapter := &NativeByManagerAdapter{managerName: "apt"}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, method, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if resolved.Identity.Package != tool.Name {
		t.Fatalf("resolved package = %q, want %q", resolved.Identity.Package, tool.Name)
	}
}

func TestNativeAdapterV2ResolveRejectsUnresolvable(t *testing.T) {
	tool := &config.Tool{Name: "git"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "git"}}
	intent := canonicalInstallPlan("git", "native")
	adapter := NewNativeAdapter("debian")

	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, nil); err == nil {
		t.Fatal("ResolvePlan(nil intent) should fail")
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, nil, mc, intent); err == nil {
		t.Fatal("ResolvePlan(nil tool) should fail")
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, nil, intent); err == nil {
		t.Fatal("ResolvePlan(nil method) should fail")
	}
	noPkgIntent := plan.New("git", "native", true)
	noPkgIntent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &noPkgIntent); err == nil {
		t.Fatal("ResolvePlan(intent without package) should fail")
	}
	probing := NewNativeAdapter("")
	if _, err := probing.ResolvePlan(context.Background(), &run.FakeRunner{ExitCode: 1}, tool, mc, intent); err == nil {
		t.Fatal("ResolvePlan without a detectable manager should fail")
	}
}

func TestNativeAdapterV2Observe(t *testing.T) {
	tool := &config.Tool{Name: "git"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "git"}}
	adapter := NewNativeAdapter("debian")

	presentRunner := &dpkgSequenceRunner{results: []run.Result{dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	present, err := adapter.Observe(context.Background(), presentRunner, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if present.Presence != plan.PresencePresent || present.Identity.Package != "git" {
		t.Fatalf("Observe() = %#v, want present git", present)
	}

	absentRunner := &dpkgSequenceRunner{results: []run.Result{{ExitCode: 1}, dpkgQueryResult("dpkg", "install ok installed")}}
	absent, err := adapter.Observe(context.Background(), absentRunner, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if absent.Presence != plan.PresenceAbsent || len(absent.KnownFields) != 0 {
		t.Fatalf("Observe() = %#v, want absent without identity", absent)
	}

	unknownRunner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("dpkg", "install ok installed")}}
	unknown, err := adapter.Observe(context.Background(), unknownRunner, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if unknown.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe() presence = %q, want unknown for empty target output", unknown.Presence)
	}

	boom := errors.New("spawn failed")
	brokenRunner := &dpkgSequenceRunner{results: []run.Result{{Err: boom}}}
	broken, err := adapter.Observe(context.Background(), brokenRunner, tool, mc)
	if !errors.Is(err, boom) {
		t.Fatalf("Observe() error = %v, want spawn failure", err)
	}
	if broken.Presence != plan.PresenceBroken {
		t.Fatalf("Observe() presence = %q, want broken", broken.Presence)
	}

	emptyRunner := &dpkgSequenceRunner{}
	empty, err := adapter.Observe(context.Background(), emptyRunner, tool, &config.MethodCandidate{Kind: "native", Config: map[string]any{}})
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if empty.Presence != plan.PresenceAbsent || len(emptyRunner.calls) != 0 {
		t.Fatalf("Observe() = %#v, want absent for empty pkg without probe", empty)
	}

	if _, err := adapter.Observe(context.Background(), &run.FakeRunner{}, nil, mc); err == nil {
		t.Fatal("Observe(nil tool) should fail")
	}
	if _, err := adapter.Observe(context.Background(), &run.FakeRunner{}, tool, nil); err == nil {
		t.Fatal("Observe(nil method) should fail")
	}
}

func TestNativeAdapterObserveAbsentGenericManagerReportsReason(t *testing.T) {
	adapter := NewNativeAdapter("alpine")
	tool := &config.Tool{Name: "tree"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "tree"}}

	observed, err := adapter.Observe(context.Background(), &run.FakeRunner{ExitCode: 1}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if observed.Presence != plan.PresenceAbsent {
		t.Fatalf("Observe() presence = %q, want absent", observed.Presence)
	}
	if !strings.Contains(observed.Detail, "tree") || !strings.Contains(observed.Detail, "not installed") {
		t.Fatalf("Observe() detail = %q, want the package named as not installed", observed.Detail)
	}
}

func TestDpkgProviderAliasesUseAuthoritativeObservation(t *testing.T) {
	tool := &config.Tool{Name: "git"}
	method := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "git"}}
	adapters := []struct {
		name    string
		adapter AdapterV2
	}{
		{name: "termux native provider", adapter: NewNativeAdapter("termux")},
		{name: "explicit apt manager alias", adapter: &NativeByManagerAdapter{managerName: "apt"}},
	}
	for _, tc := range adapters {
		t.Run(tc.name, func(t *testing.T) {
			runner := &dpkgSequenceRunner{results: []run.Result{
				dpkgQueryResult("git", "hold ok installed"),
				dpkgQueryResult("dpkg", "install ok installed"),
			}}
			observation, err := tc.adapter.Observe(context.Background(), runner, tool, method)
			if err != nil {
				t.Fatalf("Observe() error = %v", err)
			}
			if observation.Presence != plan.PresencePresent || observation.Identity.Package != "git" {
				t.Fatalf("Observe() = %#v, want present git", observation)
			}
		})
	}
}

func TestNativeAdapterV2InstallResolved(t *testing.T) {
	tool := &config.Tool{Name: "git"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "git"}}
	adapter := NewNativeAdapter("debian")
	runner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, canonicalInstallPlan("git", "native")); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	if len(runner.calls) == 0 || runner.calls[0].Name != "sudo" {
		t.Fatalf("InstallResolved() calls = %#v, want elevated install", runner.calls)
	}
	found := false
	for _, arg := range runner.calls[0].Args {
		if arg == "git" {
			found = true
		}
	}
	if !found {
		t.Fatalf("InstallResolved() args = %v, want package git", runner.calls[0].Args)
	}
	if err := adapter.InstallResolved(context.Background(), &run.FakeRunner{}, tool, mc, nil); err == nil {
		t.Fatal("InstallResolved(nil plan) should fail")
	}
}

func TestNativeAdapterV2InstallResolvedUsesResolvedPackage(t *testing.T) {
	tool := &config.Tool{Name: "fd"}
	mc := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "fd", "pkg_overrides": map[string]any{"apt": "fd-find"}}}
	adapter := NewNativeAdapter("debian")
	resolved := canonicalInstallPlan("fd", "native")
	resolved.Identity.Package = "fd-find"
	mc.Config["pkg"] = "wrong-package"
	mc.Config["pkg_overrides"] = map[string]any{"apt": "also-wrong"}

	runner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("fd-find", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	found := false
	for _, call := range runner.calls {
		for _, arg := range call.Args {
			if arg == "wrong-package" || arg == "also-wrong" || arg == "fd" {
				t.Fatalf("InstallResolved() used method config instead of resolved package: %#v", runner.calls)
			}
			if arg == "fd-find" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("InstallResolved() did not use resolved package identity: %#v", runner.calls)
	}
}

func TestNativeV2InstallResolvedRejectsNonCanonicalOperations(t *testing.T) {
	adapters := []struct {
		name string
		kind string
		call func(context.Context, run.Runner, *config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan) error
	}{
		{"native", "native", NewNativeAdapter("debian").InstallResolved},
		{"apt", "apt", (&NativeByManagerAdapter{managerName: "apt"}).InstallResolved},
		{"winget", "winget", (&NativeByManagerAdapter{managerName: "winget"}).InstallResolved},
	}
	for _, adapter := range adapters {
		t.Run(adapter.name, func(t *testing.T) {
			intent := canonicalInstallPlan("demo", adapter.kind)
			cases := []struct {
				name       string
				operations []plan.Operation
			}{
				{"extra", append(append([]plan.Operation(nil), intent.Operations...), plan.Operation{Kind: "arbitrary", Effect: plan.EffectMutation})},
				{"none", nil},
				{"arbitrary", []plan.Operation{{Kind: "install", Effect: plan.EffectMutation, Command: []string{"sh"}, ArbitraryCode: true}}},
				{"command", []plan.Operation{{Kind: "install", Effect: plan.EffectMutation, Command: []string{"ignored"}}}},
				{"non-install", []plan.Operation{{Kind: "remove", Effect: plan.EffectMutation}}},
				{"wrong-effect", []plan.Operation{{Kind: "install", Effect: plan.EffectReadOnly}}},
				{"description", []plan.Operation{{Kind: "install", Description: "forged", Effect: plan.EffectMutation}}},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					resolved := intent.Clone()
					resolved.Operations = tc.operations
					tool := &config.Tool{Name: "demo"}
					mc := &config.MethodCandidate{Kind: adapter.kind, Config: map[string]any{"pkg": "demo"}}
					err := adapter.call(context.Background(), &run.FakeRunner{}, tool, mc, &resolved)
					want := adapter.name + ": resolved operations are unsupported"
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("InstallResolved() error = %v, want %q", err, want)
					}
				})
			}
		})
	}
}

func TestNativeByManagerAdapterV2ResolveObserveInstall(t *testing.T) {
	tool := &config.Tool{Name: "git"}
	mc := &config.MethodCandidate{Kind: "apt", Config: map[string]any{"pkg": "git"}}
	adapter := &NativeByManagerAdapter{managerName: "apt"}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if err := plan.ValidateResolution(intent, *resolved); err != nil {
		t.Fatalf("ValidateResolution() error = %v", err)
	}

	observeRunner := &dpkgSequenceRunner{results: []run.Result{dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	observation, err := adapter.Observe(context.Background(), observeRunner, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if observation.Presence != plan.PresencePresent || observation.Identity.Package != "git" {
		t.Fatalf("Observe() = %#v, want present git", observation)
	}
	absentRunner := &dpkgSequenceRunner{results: []run.Result{{ExitCode: 1}, dpkgQueryResult("dpkg", "install ok installed")}}
	absent, err := adapter.Observe(context.Background(), absentRunner, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if absent.Presence != plan.PresenceAbsent {
		t.Fatalf("Observe() presence = %q, want absent", absent.Presence)
	}

	mc.Config["pkg"] = "wrong-package"
	installRunner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	if err := adapter.InstallResolved(context.Background(), installRunner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	if len(installRunner.calls) == 0 || installRunner.calls[0].Name != "sudo" {
		t.Fatalf("InstallResolved() calls = %#v, want elevated install", installRunner.calls)
	}
	for _, arg := range installRunner.calls[0].Args {
		if arg == "wrong-package" {
			t.Fatalf("InstallResolved() used mutated method package: %#v", installRunner.calls)
		}
	}

	unknown := &NativeByManagerAdapter{managerName: "nonexistent"}
	if _, err := unknown.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent); err == nil {
		t.Fatal("ResolvePlan(unknown manager) should fail")
	}
	missing, err := unknown.Observe(context.Background(), &run.FakeRunner{}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if missing.Presence != plan.PresenceAbsent {
		t.Fatalf("Observe() presence = %q, want absent for unknown manager", missing.Presence)
	}
}

func wingetV2TestMethod() (*config.Tool, *config.MethodCandidate) {
	tool := &config.Tool{Name: "git"}
	mc := &config.MethodCandidate{Kind: "winget", Config: map[string]any{
		"pkg": "Git.Git", "version": "2.53.0", "source": "winget",
		"scope": "machine", "architecture": "x64", "installer_type": "msi",
	}}
	return tool, mc
}

func TestNativeByManagerWingetV2ObserveReportsVersionIdentity(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	adapter := &NativeByManagerAdapter{managerName: "winget"}

	observation, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.53.0 x64 winget\n")}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if observation.Presence != plan.PresencePresent {
		t.Fatalf("Observe() presence = %q, want present", observation.Presence)
	}
	if observation.Identity.Package != "Git.Git" || observation.Identity.Version != "2.53.0" || observation.Identity.Source != "winget" {
		t.Fatalf("Observe() identity = %#v, want package/version/source", observation.Identity)
	}

	absent, err := adapter.Observe(context.Background(), &run.FakeRunner{ExitCode: 1}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if absent.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe() presence = %q, want unknown on generic non-zero exit", absent.Presence)
	}

	unparseable, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: "no matching packages\n"}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if unparseable.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe() presence = %q, want unknown when output has no package row", unparseable.Presence)
	}
}

// WinGet distinguishes a verified no-results HRESULT from inventory failures.
// A query failure must not be mistaken for evidence permitting installation.
func TestWingetObserveRequiresValidatedInventory(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	type wingetObserver interface {
		Observe(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) (plan.Observation, error)
		Check(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool
	}
	for _, adapter := range []struct {
		name string
		impl wingetObserver
	}{
		{"native clan", NewNativeAdapter("windows")},
		{"explicit winget", &NativeByManagerAdapter{managerName: "winget"}},
	} {
		t.Run(adapter.name, func(t *testing.T) {
			for _, tt := range []struct {
				name   string
				exit   int
				stdout string
				want   plan.PresenceState
			}{
				{"installed", 0, wingetTestTable("Git Git.Git 2.53.0 x64 winget\n"), plan.PresencePresent},
				{"verified no packages", -1978335212, "No package found matching input criteria.\n", plan.PresenceAbsent},
				{"generic query failure", 1, "", plan.PresenceUnknown},
				{"winget command failed", -1978335229, "", plan.PresenceUnknown},
				{"success without inventory", 0, "", plan.PresenceUnknown},
				{"unrecognized response", 0, "No package found matching input criteria.\n", plan.PresenceUnknown},
				{"wrong package row", 0, wingetTestTable("Git Other.Git 2.53.0 x64 winget\n"), plan.PresenceUnknown},
				{"conflicting duplicate rows", 0, wingetTestTable("Git Git.Git 2.53.0 x64 winget\nGit Git.Git 2.52.0 x86 winget\n"), plan.PresenceUnknown},
				{"repeated identical rows", 0, wingetTestTable("Git Git.Git 2.53.0 x64 winget\nGit Git.Git 2.53.0 x64 winget\n"), plan.PresenceUnknown},
				{"incomplete row followed by present row", 0, wingetTestTable("Git Git.Git\nGit Git.Git 2.53.0 x64 winget\n"), plan.PresenceUnknown},
				{"unrelated row before matching row", 0, wingetTestTable("Other Other.App 1.2.0 winget\nGit Git.Git 2.53.0 x64 winget\n"), plan.PresencePresent},
			} {
				t.Run(tt.name, func(t *testing.T) {
					rn := &run.FakeRunner{ExitCode: tt.exit, Stdout: tt.stdout}
					got, err := adapter.impl.Observe(context.Background(), rn, tool, mc)
					if err != nil {
						t.Fatalf("Observe() error = %v", err)
					}
					if got.Presence != tt.want {
						t.Fatalf("Observe() = %+v, want %s", got, tt.want)
					}
					if tt.want != plan.PresencePresent && (len(got.KnownFields) != 0 || len(got.Resources) != 0 || got.Identity != (plan.ObservedIdentity{})) {
						t.Fatalf("inconclusive inventory supplied identity: %+v", got)
					}
					if checked := adapter.impl.Check(context.Background(), &run.FakeRunner{ExitCode: tt.exit, Stdout: tt.stdout}, tool, mc); checked != (tt.want == plan.PresencePresent) {
						t.Fatalf("Check() = %t, want %t", checked, tt.want == plan.PresencePresent)
					}
				})
			}
			t.Run("incomplete captured output", func(t *testing.T) {
				rn := &run.FakeRunner{
					Stdout:  wingetTestTable("Git Git.Git 2.53.0 x64 winget\n"),
					WaitErr: errors.New("output capture incomplete"),
				}
				got, err := adapter.impl.Observe(context.Background(), rn, tool, mc)
				if err != nil || got.Presence != plan.PresenceUnknown || len(got.KnownFields) != 0 {
					t.Fatalf("Observe() = %+v, %v, want unknown with no evidence", got, err)
				}
				if adapter.impl.Check(context.Background(), rn, tool, mc) {
					t.Fatal("Check() accepted incomplete inventory")
				}
			})
		})
	}
}

func TestNativeByManagerWingetInstalledVersionRejectsAmbiguousInventory(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	adapter := &NativeByManagerAdapter{managerName: "winget"}
	for _, tt := range []struct {
		name   string
		stdout string
		valid  bool
	}{
		{"one row", wingetTestTable("Git Git.Git 2.53.0 winget\n"), true},
		{"conflicting versions", wingetTestTable("Git Git.Git 2.53.0 winget\nGit Git.Git 2.52.0 winget\n"), false},
		{"duplicate rows", wingetTestTable("Git Git.Git 2.53.0 winget\nGit Git.Git 2.53.0 winget\n"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := adapter.InstalledVersion(context.Background(), &run.FakeRunner{Stdout: tt.stdout}, tool, mc)
			if tt.valid && (err != nil || got != "2.53.0") {
				t.Fatalf("InstalledVersion() = %q, %v, want 2.53.0", got, err)
			}
			if !tt.valid && err == nil {
				t.Fatalf("InstalledVersion() = %q, want ambiguity error", got)
			}
		})
	}
}

func TestNativeByManagerWingetV2ObserveReconcilesDrift(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	adapter := &NativeByManagerAdapter{managerName: "winget"}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatal(err)
	}

	drifted, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.52.0 winget\n")}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	// Version drift stays observable as present-with-identity instead of
	// collapsing to absent: the reconciler reports drifted.
	if drifted.Presence != plan.PresencePresent || drifted.Identity.Version != "2.52.0" {
		t.Fatalf("Observe() = %#v, want present with observed 2.52.0", drifted)
	}
	result := plan.Reconcile(intent.Identity, drifted)
	if result.State != plan.StateDrifted {
		t.Fatalf("Reconcile() state = %q, want drifted; result = %#v", result.State, result)
	}
	found := false
	for _, drift := range result.Drift {
		if drift.Field == plan.FieldVersion && drift.Desired == "2.53.0" && drift.Observed == "2.52.0" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Reconcile() drift = %#v, want version 2.53.0 -> 2.52.0", result.Drift)
	}

	matched, err := adapter.Observe(context.Background(), &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.53.0 winget\n")}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	matchedResult := plan.Reconcile(intent.Identity, matched)
	if len(matchedResult.Drift) != 0 {
		t.Fatalf("Reconcile() drift = %#v, want none for matching version", matchedResult.Drift)
	}
}

func TestNativeByManagerWingetV2InstallResolvedUsesResolvedIdentity(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	adapter := &NativeByManagerAdapter{managerName: "winget"}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if err := plan.ValidateResolution(intent, *resolved); err != nil {
		t.Fatalf("ValidateResolution() error = %v", err)
	}

	// The resolved plan is authoritative for identity dimensions. Mutating the
	// candidate after resolution must not redirect the package, version, source,
	// scope, or architecture selected for installation. installer_type is an
	// execution-only field and remains read from the candidate.
	for key, value := range map[string]any{
		"pkg": "Other.Package", "version": "9.9.9", "source": "other-source",
		"scope": "user", "architecture": "arm64", "installer_type": "zip",
	} {
		mc.Config[key] = value
	}
	runner := &run.FakeRunner{ExitCode: 0}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "winget" {
		t.Fatalf("InstallResolved() calls = %#v, want one winget call", runner.Calls)
	}
	want := []string{"install", "--id", "Git.Git", "--exact", "--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity", "--version", "2.53.0", "--source", "winget", "--scope", "machine", "--architecture", "x64", "--installer-type", "zip"}
	got := runner.Calls[0].Args
	if len(got) != len(want) {
		t.Fatalf("InstallResolved() args = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("InstallResolved() args = %v, want %v", got, want)
		}
	}
}

func TestNativeByManagerWingetV2ExecuteFieldsChangeCommand(t *testing.T) {
	fields := []struct {
		name  string
		value string
		flag  string
	}{
		{"pkg", "Other.Package", "--id"},
		{"version", "9.9.9", "--version"},
		{"source", "other-source", "--source"},
		{"scope", "user", "--scope"},
		{"architecture", "arm64", "--architecture"},
		{"installer_type", "zip", "--installer-type"},
	}
	for _, field := range fields {
		t.Run(field.name, func(t *testing.T) {
			toolA, methodA := wingetV2TestMethod()
			toolB, methodB := wingetV2TestMethod()
			methodB.Config[field.name] = field.value
			adapter := &NativeByManagerAdapter{managerName: "winget"}
			install := func(tool *config.Tool, method *config.MethodCandidate) []run.FakeCall {
				t.Helper()
				intent, err := planner.BuildCandidateIntent(tool, method)
				if err != nil {
					t.Fatal(err)
				}
				resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, method, &intent)
				if err != nil {
					t.Fatal(err)
				}
				runner := &run.FakeRunner{}
				if err := adapter.InstallResolved(context.Background(), runner, tool, method, resolved); err != nil {
					t.Fatal(err)
				}
				if len(runner.Calls) != 1 {
					t.Fatalf("InstallResolved() calls = %#v, want one call", runner.Calls)
				}
				return runner.Calls
			}
			callA, callB := install(toolA, methodA), install(toolB, methodB)
			if equalFakeCall(callA[0], callB[0]) {
				t.Fatalf("changing %s did not change install command: A=%#v B=%#v", field.name, callA[0], callB[0])
			}
			if field.name == "pkg" && (!hasFlagValue(callA[0].Args, field.flag, "Git.Git") || !hasFlagValue(callB[0].Args, field.flag, field.value)) {
				t.Fatalf("commands A=%v B=%v do not select configured package identities", callA[0].Args, callB[0].Args)
			}
			if field.name != "pkg" && !hasFlagValue(callB[0].Args, field.flag, field.value) {
				t.Fatalf("B command %v does not include %s=%q", callB[0].Args, field.flag, field.value)
			}
		})
	}
}

func TestNativeByManagerWingetV2VerifyFieldsChangeObservation(t *testing.T) {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"pkg", "Other.Package"},
		{"version", "9.9.9"},
		{"source", "other-source"},
	} {
		t.Run(field.name, func(t *testing.T) {
			toolA, methodA := wingetV2TestMethod()
			toolB, methodB := wingetV2TestMethod()
			methodB.Config[field.name] = field.value
			adapter := &NativeByManagerAdapter{managerName: "winget"}
			outputA, outputB := wingetTestTable("Git Git.Git 2.53.0 x64 winget\n"), wingetTestTable("Git Git.Git 2.53.0 x64 winget\n")
			if field.name == "pkg" {
				outputB = wingetTestTable("Other Other.Package 2.53.0 x64 winget\n")
			}
			runnerA := &run.FakeRunner{Stdout: outputA}
			runnerB := &run.FakeRunner{Stdout: outputB}
			observationA, err := adapter.Observe(context.Background(), runnerA, toolA, methodA)
			if err != nil {
				t.Fatal(err)
			}
			observationB, err := adapter.Observe(context.Background(), runnerB, toolB, methodB)
			if err != nil {
				t.Fatal(err)
			}
			if len(runnerA.Calls) != 1 || len(runnerB.Calls) != 1 {
				t.Fatalf("Observe calls A=%#v B=%#v, want one query each", runnerA.Calls, runnerB.Calls)
			}
			if field.name == "pkg" && equalFakeCall(runnerA.Calls[0], runnerB.Calls[0]) {
				t.Fatalf("changing pkg did not change verification query: %#v", runnerA.Calls[0])
			}
			if field.name == "source" && equalFakeCall(runnerA.Calls[0], runnerB.Calls[0]) {
				t.Fatalf("changing source did not change verification query: %#v", runnerA.Calls[0])
			}
			intentA, err := planner.BuildCandidateIntent(toolA, methodA)
			if err != nil {
				t.Fatal(err)
			}
			intentB, err := planner.BuildCandidateIntent(toolB, methodB)
			if err != nil {
				t.Fatal(err)
			}
			resultA, resultB := plan.Reconcile(intentA.Identity, observationA), plan.Reconcile(intentB.Identity, observationB)
			if field.name == "pkg" {
				if resultA.Observed.Package != "Git.Git" || resultB.Observed.Package != "Other.Package" {
					t.Fatalf("changing pkg did not change observed identity: A=%#v B=%#v", resultA, resultB)
				}
			} else {
				wantField := plan.FieldVersion
				if field.name == "source" {
					wantField = plan.FieldSource
				}
				if hasDrift(resultA, wantField) || !hasDrift(resultB, wantField) {
					t.Fatalf("changing %s did not change reconciled field drift: A=%#v B=%#v", field.name, resultA, resultB)
				}
			}
		})
	}
}

func TestNativeAdapterV2PackageFieldChangesExecuteAndVerify(t *testing.T) {
	tool := &config.Tool{Name: "demo"}
	methodA := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "demo"}}
	methodB := &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "demo-alt"}}
	adapter := NewNativeAdapter("debian")
	install := func(method *config.MethodCandidate) run.FakeCall {
		t.Helper()
		intent, err := planner.BuildCandidateIntent(tool, method)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, method, &intent)
		if err != nil {
			t.Fatal(err)
		}
		runner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult(resolved.Identity.Package, "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
		if err := adapter.InstallResolved(context.Background(), runner, tool, method, resolved); err != nil {
			t.Fatal(err)
		}
		for _, call := range runner.calls {
			if call.Name == "sudo" {
				return call
			}
		}
		t.Fatalf("InstallResolved() calls = %#v, want apt-get", runner.calls)
		return run.FakeCall{}
	}
	callA, callB := install(methodA), install(methodB)
	if equalFakeCall(callA, callB) || !contains(callA.Args, "demo") || !contains(callB.Args, "demo-alt") {
		t.Fatalf("native pkg was not observable in execute command: A=%#v B=%#v", callA, callB)
	}

	observe := func(method *config.MethodCandidate) (plan.Observation, run.FakeCall) {
		t.Helper()
		runner := &dpkgSequenceRunner{results: []run.Result{dpkgQueryResult(method.Config["pkg"].(string), "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
		observation, err := adapter.Observe(context.Background(), runner, tool, method)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range runner.calls {
			if contains(call.Args, method.Config["pkg"].(string)) {
				return observation, call
			}
		}
		t.Fatalf("Observe() calls = %#v, want package identity in query", runner.calls)
		return observation, run.FakeCall{}
	}
	observationA, queryA := observe(methodA)
	observationB, queryB := observe(methodB)
	if equalFakeCall(queryA, queryB) || !contains(queryA.Args, "demo") || !contains(queryB.Args, "demo-alt") {
		t.Fatalf("native pkg was not observable in verification query: A=%#v B=%#v", queryA, queryB)
	}
	if observationA.Identity.Package != "demo" || observationB.Identity.Package != "demo-alt" {
		t.Fatalf("native observations A=%#v B=%#v, want configured package identities", observationA, observationB)
	}
}

func equalFakeCall(a, b run.FakeCall) bool {
	if a.Name != b.Name || a.Dir != b.Dir || len(a.Args) != len(b.Args) {
		return false
	}
	for i := range a.Args {
		if a.Args[i] != b.Args[i] {
			return false
		}
	}
	return true
}

func hasFlagValue(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func contains(args []string, value string) bool {
	for _, arg := range args {
		if arg == value {
			return true
		}
	}
	return false
}

func hasDrift(result plan.VerificationResult, field plan.IdentityField) bool {
	for _, drift := range result.Drift {
		if drift.Field == field {
			return true
		}
	}
	return false
}

func TestMacPortsInventoryFailsClosed(t *testing.T) {
	cases := []struct {
		name, output   string
		present, known bool
	}{
		{"installed", "The following ports are currently installed:\n  textproc/git-delta @0.20.1_0 (active)\n", true, true},
		{"bare inventory name for category-qualified request", "The following ports are currently installed:\n  git-delta @0.20.1_0 (active)\n", true, true},
		{"inactive", "The following ports are currently installed:\n  textproc/git-delta @0.20.0_0\n", false, true},
		{"inactive and active", "The following ports are currently installed:\n  textproc/git-delta @0.20.0_0\n  textproc/git-delta @0.20.1_0 (active)\n", true, true},
		{"explicitly empty inventory", "No ports are installed.\n", false, true},
		{"requested port absent", "None of the specified ports are installed.\n", false, true},
		{"other installed port", "The following ports are currently installed:\n  devel/cmake @3.30.0_0 (active)\n", false, false},
		{"version missing", "The following ports are currently installed:\n  textproc/git-delta @ (active)\n", false, false},
		{"malformed", "The following ports are currently installed:\n  textproc/git-delta installed\n", false, false},
		{"empty heading", "The following ports are currently installed:\n", false, false},
		{"unrecognized", "unexpected output\n", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			present, known := macPortsInstalled([]byte(tc.output), "textproc/git-delta")
			if present != tc.present || known != tc.known {
				t.Fatalf("macPortsInstalled() = (%v, %v), want (%v, %v)", present, known, tc.present, tc.known)
			}
		})
	}
}

func TestMacPortsCompatibilityRequiresMacOSClan(t *testing.T) {
	adapter := &NativeByManagerAdapter{managerName: "port"}
	for _, tc := range []struct {
		clan    string
		wantErr bool
	}{
		{clan: "macos"},
		{clan: "debian", wantErr: true},
		{clan: "", wantErr: true},
	} {
		err := adapter.CheckHostCompatibility(nil, nil, nil, nil, tc.clan)
		if (err != nil) != tc.wantErr {
			t.Fatalf("CheckHostCompatibility(%q) = %v; want error = %v", tc.clan, err, tc.wantErr)
		}
	}
}

func TestMacPortsInstallFailsWhenPostconditionIsMissing(t *testing.T) {
	tool := &config.Tool{Name: "git-delta"}
	method := &config.MethodCandidate{Kind: "port", Config: map[string]any{"pkg": "git-delta"}}
	runner := &run.FakeRunner{
		ExitCode:  0,
		Stdout:    "None of the specified ports are installed.\n",
		LookPaths: map[string]bool{"port": false, "/opt/local/bin/port": true},
	}
	adapter := &NativeByManagerAdapter{managerName: "port"}
	resolved := canonicalInstallPlan("git-delta", "port")
	if err := adapter.InstallResolved(context.Background(), runner, tool, method, resolved); err == nil || !strings.Contains(err.Error(), "did not confirm") {
		t.Fatalf("InstallResolved() error = %v; want failed MacPorts postcondition", err)
	}
	var installed, verified bool
	for _, call := range runner.Calls {
		if call.Name == "sudo" && strings.Join(call.Args, " ") == "/opt/local/bin/port install git-delta" {
			installed = true
		}
		if call.Name == "/opt/local/bin/port" && strings.Join(call.Args, " ") == "installed git-delta and active" {
			verified = true
		}
	}
	if !installed || !verified {
		t.Fatalf("InstallResolved() calls = %+v; want MacPorts install and postcondition check", runner.Calls)
	}
}

func TestMacPortsRemoveUsesExplicitManager(t *testing.T) {
	tool := &config.Tool{Name: "git-delta"}
	method := &config.MethodCandidate{Kind: "port", Config: map[string]any{"pkg": "git-delta"}}
	runner := &run.FakeRunner{
		ExitCode:  0,
		LookPaths: map[string]bool{"port": false, "/opt/local/bin/port": true},
	}
	adapter := &NativeByManagerAdapter{managerName: "port"}
	if err := adapter.Remove(context.Background(), runner, tool, method); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	var removed bool
	for _, call := range runner.Calls {
		if call.Name == "sudo" && strings.Join(call.Args, " ") == "/opt/local/bin/port uninstall git-delta" {
			removed = true
		}
		if call.Name == "brew" {
			t.Fatalf("Remove() called Homebrew: %+v", runner.Calls)
		}
	}
	if !removed {
		t.Fatalf("Remove() calls = %+v; want MacPorts removal", runner.Calls)
	}
}

func TestMacPortsRemoveRejectsMissingPackage(t *testing.T) {
	runner := &run.FakeRunner{LookPaths: map[string]bool{"port": true}}
	adapter := &NativeByManagerAdapter{managerName: "port"}
	err := adapter.Remove(context.Background(), runner, nil, &config.MethodCandidate{Kind: "port"})
	if err == nil || !strings.Contains(err.Error(), "no package name") {
		t.Fatalf("Remove() error = %v, want missing package error", err)
	}
	if len(runner.Calls) > 0 {
		t.Fatalf("Remove() invoked a process without a package: %+v", runner.Calls)
	}
}

func TestMacPortsAdapterObservesInventoryFailClosed(t *testing.T) {
	tool := &config.Tool{Name: "git-delta"}
	mc := &config.MethodCandidate{Kind: "port", Config: map[string]any{"pkg": "textproc/git-delta"}}
	adapter := &NativeByManagerAdapter{managerName: "port"}
	for _, tc := range []struct {
		output   string
		exitCode int
		want     plan.PresenceState
	}{
		{"The following ports are currently installed:\n  textproc/git-delta @0.20.1_0 (active)\n", 0, plan.PresencePresent},
		{"The following ports are currently installed:\n  git-delta @0.20.1_0 (active)\n", 0, plan.PresencePresent},
		{"No ports are installed.\n", 0, plan.PresenceAbsent},
		{"unrecognized output\n", 0, plan.PresenceUnknown},
		{"None of the specified ports are installed.\n", 1, plan.PresenceUnknown},
		{"The following ports are currently installed:\n  devel/cmake @3.30.0_0 (active)\n", 0, plan.PresenceUnknown},
	} {
		rn := &run.FakeRunner{ExitCode: tc.exitCode, Stdout: tc.output}
		got, err := adapter.Observe(context.Background(), rn, tool, mc)
		if err != nil {
			t.Fatal(err)
		}
		if got.Presence != tc.want {
			t.Fatalf("Observe() presence = %q, want %q", got.Presence, tc.want)
		}
		if len(rn.Calls) == 0 || rn.Calls[len(rn.Calls)-1].Name != "port" || !contains(rn.Calls[len(rn.Calls)-1].Args, "installed") {
			t.Fatalf("Observe() did not query MacPorts inventory: %+v", rn.Calls)
		}
	}

	partial := &run.FakeRunner{ExitCode: 0, Stdout: "The following ports are currently installed:\n  git-delta @0.20.1_0 (active)\n", WaitErr: errors.New("pipe wait failed")}
	got, err := adapter.Observe(context.Background(), partial, tool, mc)
	if err != nil || got.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe() with incomplete output = (%#v, %v), want unknown without error", got, err)
	}
	if adapter.Check(context.Background(), &run.FakeRunner{ExitCode: 0, Stdout: partial.Stdout, WaitErr: partial.WaitErr}, tool, mc) {
		t.Fatal("Check() accepted incomplete MacPorts inventory output")
	}
	if err := verifyNativeInstall(context.Background(), &run.FakeRunner{ExitCode: 0, Stdout: partial.Stdout, WaitErr: partial.WaitErr}, "native(port)", "macos", "textproc/git-delta", "port"); err == nil {
		t.Fatal("verifyNativeInstall() accepted incomplete MacPorts inventory output")
	}
	spawnErr := errors.New("MacPorts process could not be started")
	broken, err := adapter.Observe(context.Background(), &run.FakeRunner{Err: spawnErr}, tool, mc)
	if !errors.Is(err, spawnErr) || broken.Presence != plan.PresenceBroken {
		t.Fatalf("Observe() spawn failure = (%#v, %v), want broken and original error", broken, err)
	}
}

// wingetTestTable emits a realistic fixed-column WinGet list rather than
// unstructured rows, which must never count as proof of installed identity.
func wingetTestTable(rows string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-20s %-28s %-16s %-12s %s\n", "Name", "Id", "Version", "Available", "Source")
	b.WriteString(strings.Repeat("-", 90) + "\n")
	for _, row := range strings.Split(strings.TrimSpace(rows), "\n") {
		fields := strings.Fields(row)
		if len(fields) < 2 {
			continue
		}
		name, id, version, available, source := fields[0], fields[1], "", "", ""
		if len(fields) > 2 {
			version = fields[2]
		}
		if len(fields) == 4 {
			source = fields[3]
		}
		if len(fields) >= 5 {
			available, source = fields[3], fields[4]
		}
		fmt.Fprintf(&b, "%-20s %-28s %-16s %-12s %s\n", name, id, version, available, source)
	}
	return b.String()
}

func TestWingetInventoryStructuredTableBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, stdout    string
		version, source string
		ok              bool
	}{
		{
			name: "padded name and crlf",
			stdout: "Warning: checking inventory\r\n" + strings.ReplaceAll(
				fmt.Sprintf("%-20s %-28s %-16s %-12s %s\n", "Name", "Id", "Version", "Available", "Source")+
					strings.Repeat("-", 90)+"\n"+
					fmt.Sprintf("%-20s %-28s %-16s %-12s %s\n", "Git for Windows", "Git.Git", "2.53.0", "", "winget"), "\n", "\r\n"),
			version: "2.53.0", source: "winget", ok: true,
		},
		{name: "two tables", stdout: wingetTestTable("Git Git.Git 2.53.0 winget") + wingetTestTable("Git Git.Git 2.52.0 winget")},
		{name: "truncated id", stdout: wingetTestTable("Git Git.Gi… 2.53.0 winget")},
		{name: "missing version", stdout: wingetTestTable("Git Git.Git")},
		{name: "nonstandard headings", stdout: strings.Replace(wingetTestTable("Git Git.Git 2.53.0 winget"), "Version", "Versão ", 1)},
		{name: "misleading footer header", stdout: wingetTestTable("Git Git.Git 2.53.0 winget") +
			"Name Id Version Source\n" + strings.Repeat("-", 90) + "\nGit Git.Git 2.53.0 winget\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version, source, ok := wingetPackageFromOutput([]byte(tc.stdout), "Git.Git")
			if version != tc.version || source != tc.source || ok != tc.ok {
				t.Fatalf("wingetPackageFromOutput() = (%q, %q, %t), want (%q, %q, %t)", version, source, ok, tc.version, tc.source, tc.ok)
			}
		})
	}
}

func TestWingetInventoryRejectsUnstructuredOrMisalignedLines(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	cases := []struct{ name, stdout string }{
		{"unstructured exact row", "Git Git.Git 2.53.0 winget\n"},
		{"diagnostic claims identity", "Warning: Git.Git 2.53.0 was not checked\n"},
		{"missing table separator", "Name                 Id                           Version          Available    Source\nGit                  Git.Git                      2.53.0                       winget\n"},
		{"package name not package id", wingetTestTable("Git.Git Other.Package 2.53.0 winget\n")},
	}
	for _, adapter := range []struct {
		name string
		impl interface {
			Observe(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) (plan.Observation, error)
			Check(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool
		}
	}{
		{"native clan", NewNativeAdapter("windows")},
		{"explicit winget", &NativeByManagerAdapter{managerName: "winget"}},
	} {
		for _, tc := range cases {
			t.Run(adapter.name+"/"+tc.name, func(t *testing.T) {
				observation, err := adapter.impl.Observe(context.Background(), &run.FakeRunner{Stdout: tc.stdout}, tool, mc)
				if err != nil || observation.Presence != plan.PresenceUnknown || len(observation.KnownFields) != 0 {
					t.Fatalf("Observe() = (%+v, %v), want unknown with no identity", observation, err)
				}
				if adapter.impl.Check(context.Background(), &run.FakeRunner{Stdout: tc.stdout}, tool, mc) {
					t.Fatal("Check() accepted unstructured identity")
				}
			})
		}
	}
	for _, tc := range cases {
		t.Run("InstalledVersion/"+tc.name, func(t *testing.T) {
			adapter := &NativeByManagerAdapter{managerName: "winget"}
			if version, err := adapter.InstalledVersion(context.Background(), &run.FakeRunner{Stdout: tc.stdout}, tool, mc); err == nil {
				t.Fatalf("InstalledVersion() = %q without error on unproven identity", version)
			}
		})
	}
}

func TestWingetSourceConstrainedChecksRequireObservedSource(t *testing.T) {
	tool, mc := wingetV2TestMethod()
	adapter := &NativeByManagerAdapter{managerName: "winget"}
	for _, tc := range []struct {
		name, stdout string
		want         bool
	}{
		{"matching source", wingetTestTable("Git Git.Git 2.53.0 winget"), true},
		{"different source", wingetTestTable("Git Git.Git 2.53.0 private"), false},
		{"missing source", wingetTestTable("Git Git.Git 2.53.0"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checked := adapter.Check(context.Background(), &run.FakeRunner{Stdout: tc.stdout}, tool, mc)
			if checked != tc.want {
				t.Fatalf("Check() = %t, want %t", checked, tc.want)
			}
			version, err := adapter.InstalledVersion(context.Background(), &run.FakeRunner{Stdout: tc.stdout}, tool, mc)
			if tc.want && (err != nil || version != "2.53.0") {
				t.Fatalf("InstalledVersion() = (%q, %v), want 2.53.0", version, err)
			}
			if !tc.want && err == nil {
				t.Fatalf("InstalledVersion() = %q without source mismatch error", version)
			}
		})
	}
	// When the recipe does not constrain a source, Check is allowed to
	// accept an otherwise verified package regardless of source.
	withoutSource := &config.MethodCandidate{Kind: mc.Kind, Config: map[string]any{
		"pkg": "Git.Git", "version": "2.53.0",
	}}
	if !adapter.Check(context.Background(), &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.53.0 private")}, tool, withoutSource) {
		t.Fatal("Check() rejected verified package without a source constraint")
	}
}
