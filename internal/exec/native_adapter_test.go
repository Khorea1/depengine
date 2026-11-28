package exec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func init() {
	run.OverrideElevation("sudo")
}
func TestNativeAdapterAutoDetect(t *testing.T) {
	t.Run("finds manager when one exists", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		if !adapter.Available(context.Background(), fr) {
			t.Fatal("Available should be true when manager found")
		}
	})

	t.Run("returns false when no manager", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 1}
		adapter := NewNativeAdapter("")
		if adapter.Available(context.Background(), fr) {
			t.Fatal("Available should be false when no manager")
		}
	})

	t.Run("returns false for a resolved clan with a missing manager", func(t *testing.T) {
		fr := &run.FakeRunner{LookPaths: map[string]bool{"apt": false}}
		adapter := NewNativeAdapter("debian")
		if adapter.Available(context.Background(), fr) {
			t.Fatal("Available should be false when the manager binary is absent")
		}
	})

	t.Run("returns false for an unknown clan", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("unknown")
		if adapter.Available(context.Background(), fr) {
			t.Fatal("Available should be false for an unknown clan")
		}
	})

	t.Run("caches clan after detection", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.Available(context.Background(), fr)
		callsBefore := len(fr.Calls)
		adapter.Available(context.Background(), fr)
		if len(fr.Calls) != callsBefore {
			t.Fatal("second Available should not probe again")
		}
	})
}

func TestNativeAdapterCheckWithAutoDetect(t *testing.T) {
	mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
	tool := &config.Tool{Name: "git"}

	t.Run("installed", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		if !adapter.Check(context.Background(), fr, tool, mc) {
			t.Fatal("Check should be true with exit 0")
		}
	})

	t.Run("not installed", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		fr.ExitCode = 1
		if adapter.Check(context.Background(), fr, tool, mc) {
			t.Fatal("Check should be false with exit non-zero")
		}
	})

	t.Run("empty pkg returns false", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		if adapter.Check(context.Background(), fr, tool, &config.MethodCandidate{Config: map[string]any{}}) {
			t.Fatal("Check should be false with empty pkg")
		}
	})
}

func TestNativeAdapterInstallWithAutoDetect(t *testing.T) {
	mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
	tool := &config.Tool{Name: "git"}

	t.Run("success", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		if err := adapter.Install(context.Background(), fr, tool, mc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("failure", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		fr.ExitCode = 1
		fr.Stderr = "E: failed"
		if err := adapter.Install(context.Background(), fr, tool, mc); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("install succeeds with or without sync", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		fr.Calls = nil

		if err := adapter.Install(context.Background(), fr, tool, mc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// The install command should contain the package name.
		installFound := false
		for _, c := range fr.Calls {
			for _, arg := range c.Args {
				if arg == "git" {
					installFound = true
					break
				}
			}
		}
		if !installFound {
			t.Fatalf("expected install command to contain package name 'git', got calls: %v", fr.Calls)
		}
	})
}

type nativeSequenceRunner struct {
	calls   []run.FakeCall
	results []run.Result
}

func (r *nativeSequenceRunner) Run(_ context.Context, name string, args ...string) run.Result {
	r.calls = append(r.calls, run.FakeCall{Name: name, Args: append([]string(nil), args...)})
	if len(r.results) == 0 {
		return run.Result{}
	}
	result := r.results[0]
	r.results = r.results[1:]
	return result
}

type envRecordingRunner struct {
	calls   []run.FakeCall
	envs    []map[string]string
	results []run.Result
}

func (r *envRecordingRunner) next() run.Result {
	if len(r.results) == 0 {
		return run.Result{}
	}
	result := r.results[0]
	r.results = r.results[1:]
	return result
}

func (r *envRecordingRunner) Run(_ context.Context, name string, args ...string) run.Result {
	r.calls = append(r.calls, run.FakeCall{Name: name, Args: append([]string(nil), args...)})
	r.envs = append(r.envs, nil)
	return r.next()
}

func (r *envRecordingRunner) RunWithEnv(_ context.Context, env map[string]string, _ []string, name string, args ...string) run.Result {
	copyEnv := make(map[string]string, len(env))
	for key, value := range env {
		copyEnv[key] = value
	}
	r.calls = append(r.calls, run.FakeCall{Name: name, Args: append([]string(nil), args...)})
	r.envs = append(r.envs, copyEnv)
	return r.next()
}

func TestNativeResolvedBrewInstallDisablesAutoUpdateOnlyForPinnedTap(t *testing.T) {
	type adapterCase struct {
		name    string
		install func(run.Runner, *plan.ResolvedInstallPlan) error
	}
	adapters := []adapterCase{
		{
			name: "native macOS route",
			install: func(rn run.Runner, resolved *plan.ResolvedInstallPlan) error {
				return NewNativeAdapter("macos").InstallResolved(context.Background(), rn, &config.Tool{Name: "demo"}, nil, resolved)
			},
		},
		{
			name: "explicit brew manager route",
			install: func(rn run.Runner, resolved *plan.ResolvedInstallPlan) error {
				return (&NativeByManagerAdapter{managerName: "brew"}).InstallResolved(context.Background(), rn, &config.Tool{Name: "demo"}, nil, resolved)
			},
		},
	}
	sources := []struct {
		name    string
		sources []plan.SourceReference
		wantEnv bool
	}{
		{name: "pinned tap", sources: []plan.SourceReference{{Kind: "brew-tap", Name: "vendor/tools", Revision: "0123456789abcdef"}}, wantEnv: true},
		{name: "unpinned tap", sources: []plan.SourceReference{{Kind: "brew-tap", Name: "vendor/tools"}}},
		{name: "no source"},
	}
	for _, adapter := range adapters {
		for _, source := range sources {
			t.Run(adapter.name+"/"+source.name, func(t *testing.T) {
				resolved := plan.New("demo", "native", true)
				resolved.Identity.Package = "locked/tool"
				resolved.Sources = source.sources
				resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
				rn := &envRecordingRunner{}
				if err := adapter.install(rn, &resolved); err != nil {
					t.Fatalf("InstallResolved() error = %v", err)
				}
				if len(rn.calls) != 2 {
					t.Fatalf("calls = %#v, want install and post-install verification", rn.calls)
				}
				if rn.calls[0].Name != "brew" || !slices.Equal(rn.calls[0].Args, []string{"install", "locked/tool"}) {
					t.Fatalf("install call = %#v, want brew install locked/tool", rn.calls[0])
				}
				if rn.calls[1].Name != "brew" || !slices.Equal(rn.calls[1].Args, []string{"list", "locked/tool"}) {
					t.Fatalf("verification call = %#v, want brew list locked/tool", rn.calls[1])
				}
				want := map[string]string(nil)
				if source.wantEnv {
					want = map[string]string{"HOMEBREW_NO_AUTO_UPDATE": "1"}
				}
				if !equalStringMap(rn.envs[0], want) {
					t.Fatalf("install environment = %#v, want %#v", rn.envs[0], want)
				}
				if rn.envs[1] != nil {
					t.Fatalf("verification environment = %#v, want no override", rn.envs[1])
				}
			})
		}
	}

	t.Run("non-Brew manager has no Homebrew override", func(t *testing.T) {
		resolved := plan.New("demo", "apt", true)
		resolved.Identity.Package = "demo-package"
		resolved.Sources = []plan.SourceReference{{Kind: "brew-tap", Name: "vendor/tools", Revision: "0123456789abcdef"}}
		resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
		rn := &envRecordingRunner{results: []run.Result{
			{},
			dpkgQueryResult("demo-package", "install ok installed"),
			dpkgQueryResult("dpkg", "install ok installed"),
		}}
		if err := (&NativeByManagerAdapter{managerName: "apt"}).InstallResolved(context.Background(), rn, &config.Tool{Name: "demo"}, nil, &resolved); err != nil {
			t.Fatalf("InstallResolved() error = %v", err)
		}
		if len(rn.calls) != 3 || rn.envs[0] != nil || rn.envs[1] != nil || rn.envs[2] != nil {
			t.Fatalf("calls/environments = %#v / %#v, want install and dpkg verification without overrides", rn.calls, rn.envs)
		}
	})

	t.Run("pinned tap fails closed without EnvironmentRunner", func(t *testing.T) {
		resolved := plan.New("demo", "native", true)
		resolved.Identity.Package = "locked/tool"
		resolved.Sources = []plan.SourceReference{{Kind: "brew-tap", Revision: "0123456789abcdef"}}
		resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
		rn := &nativeSequenceRunner{}
		err := NewNativeAdapter("macos").InstallResolved(context.Background(), rn, &config.Tool{Name: "demo"}, nil, &resolved)
		if err == nil || !strings.Contains(err.Error(), "does not support per-call environment") {
			t.Fatalf("InstallResolved() error = %v, want fail-closed per-call environment error", err)
		}
		if len(rn.calls) != 0 {
			t.Fatalf("calls = %#v, want no command without EnvironmentRunner", rn.calls)
		}
	})
}

func equalStringMap(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for key, value := range want {
		if got[key] != value {
			return false
		}
	}
	return true
}

func TestNativeInstallRequiresPostcondition(t *testing.T) {
	t.Run("generic native rejects false-success install", func(t *testing.T) {
		rn := &nativeSequenceRunner{results: []run.Result{
			{ExitCode: 0},
			{ExitCode: 1, Stderr: []byte("package not installed")},
		}}
		adapter := NewNativeAdapter("openbsd")
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "missing-package"}}

		err := adapter.Install(context.Background(), rn, &config.Tool{Name: "demo"}, mc)
		if err == nil || !strings.Contains(err.Error(), "could not be verified") {
			t.Fatalf("Install() error = %v, want post-install verification failure", err)
		}
	})

	t.Run("manager alias rejects false-success install", func(t *testing.T) {
		rn := &nativeSequenceRunner{results: []run.Result{
			{ExitCode: 0},
			{ExitCode: 1, Stderr: []byte("package not installed")},
			dpkgQueryResult("dpkg", "install ok installed"),
		}}
		adapter := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "missing-package"}}

		err := adapter.Install(context.Background(), rn, &config.Tool{Name: "demo"}, mc)
		if err == nil || !strings.Contains(err.Error(), "not authoritatively installed") {
			t.Fatalf("Install() error = %v, want post-install verification failure", err)
		}
	})

	t.Run("manager alias preserves independent verification binary", func(t *testing.T) {
		rn := &rpmSequenceRunner{results: []run.Result{
			{ExitCode: 0},
			rpmQueryResult("git", "x86_64"),
			rpmQueryResult("filesystem", "x86_64"),
		}}
		adapter := &NativeByManagerAdapter{managerName: "dnf5"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}

		if err := adapter.Install(context.Background(), rn, &config.Tool{Name: "git"}, mc); err != nil {
			t.Fatalf("Install() error = %v, want nil", err)
		}
	})
}

func TestPkgFromConfigResolvesClanOverrides(t *testing.T) {
	t.Run("MacPorts override cannot change default brew package", func(t *testing.T) {
		mc := &config.MethodCandidate{Config: map[string]any{
			"pkg":           "brew-package",
			"pkg_overrides": map[string]any{"port": "macports-package"},
		}}
		if got := pkgFromConfig(mc, "macos"); got != "brew-package" {
			t.Fatalf("pkgFromConfig(macos) = %q, want brew-package", got)
		}
	})
	t.Run("uses override for matching clan", func(t *testing.T) {
		mc := &config.MethodCandidate{
			Config: map[string]any{
				"pkg":           "fd",
				"pkg_overrides": map[string]any{"apt": "fd-find"},
			},
		}
		if got := pkgFromConfig(mc, "debian"); got != "fd-find" {
			t.Fatalf("on debian expected fd-find, got %q", got)
		}
	})

	t.Run("pkg overrides remain scoped to Termux and FreeBSD", func(t *testing.T) {
		mc := &config.MethodCandidate{Config: map[string]any{
			"pkg":           "default-pkg",
			"pkg_overrides": map[string]any{"pkg": "clan-pkg"},
		}}
		for _, clan := range []string{"termux", "freebsd"} {
			if got := pkgFromConfig(mc, clan); got != "clan-pkg" {
				t.Errorf("pkgFromConfig(%q) = %q, want clan-pkg", clan, got)
			}
		}
	})

	t.Run("falls back to default pkg for non-matching clan", func(t *testing.T) {
		mc := &config.MethodCandidate{
			Config: map[string]any{
				"pkg":           "fd",
				"pkg_overrides": map[string]any{"apt": "fd-find"},
			},
		}
		if got := pkgFromConfig(mc, "arch"); got != "fd" {
			t.Fatalf("on arch expected fd (default), got %q", got)
		}
	})

	t.Run("falls back to default pkg when no overrides exist", func(t *testing.T) {
		mc := &config.MethodCandidate{
			Config: map[string]any{"pkg": "fd"},
		}
		if got := pkgFromConfig(mc, "debian"); got != "fd" {
			t.Fatalf("expected fd, got %q", got)
		}
	})

	t.Run("empty clan falls back to pkg key", func(t *testing.T) {
		mc := &config.MethodCandidate{
			Config: map[string]any{"pkg": "git"},
		}
		if got := pkgFromConfig(mc, ""); got != "git" {
			t.Fatalf("expected git, got %q", got)
		}
	})

	t.Run("override keyed by alias resolves for multiple clans", func(t *testing.T) {
		// "apt" is Manager.Name for both debian and mint.
		mc := &config.MethodCandidate{
			Config: map[string]any{
				"pkg":           "tool",
				"pkg_overrides": map[string]any{"apt": "tool-apt"},
			},
		}
		if got := pkgFromConfig(mc, "debian"); got != "tool-apt" {
			t.Fatalf("on debian expected tool-apt, got %q", got)
		}
		if got := pkgFromConfig(mc, "mint"); got != "tool-apt" {
			t.Fatalf("on mint expected tool-apt, got %q", got)
		}
	})
}

func TestFindClanByManagerResolvesBinaryNameVariants(t *testing.T) {
	tests := []struct {
		binary   string
		wantClan string
	}{
		{"apt", "debian"},
		{"emerge", "gentoo"},  // reverse map: binary name differs from Manager.Name
		{"portage", "gentoo"}, // reverse map: backward compat
		{"dnf", "fedora"},
		{"brew", "macos"},
		{"nonexistent", ""},
	}
	for _, tc := range tests {
		t.Run(tc.binary, func(t *testing.T) {
			got := findClanByManager(tc.binary)
			if got != tc.wantClan {
				t.Fatalf("findClanByManager(%q) = %q, want %q", tc.binary, got, tc.wantClan)
			}
		})
	}

	// "pkg" is intentionally absent from managerNameToClan because both
	// termux and freebsd use it. The fallback loop must still resolve it
	// to one of those clans (non-deterministic which one, but both are
	// valid since they share the "pkg" binary).
	t.Run("pkg resolves to termux or freebsd via fallback", func(t *testing.T) {
		got := findClanByManager("pkg")
		if got != "termux" && got != "freebsd" {
			t.Fatalf("findClanByManager(\"pkg\") = %q, want \"termux\" or \"freebsd\"", got)
		}
	})
}

func TestNativeAdapterRemove(t *testing.T) {
	mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
	tool := &config.Tool{Name: "git"}

	t.Run("runs remove command after detection", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		adapter := NewNativeAdapter("")
		adapter.detectClan(context.Background(), fr)
		fr.Calls = nil
		fr.ExitCode = 0

		if err := adapter.Remove(context.Background(), fr, tool, mc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(fr.Calls) == 0 {
			t.Fatal("expected at least one command call")
		}
		// The remove command should contain the package name.
		removeFound := false
		for _, c := range fr.Calls {
			for _, arg := range c.Args {
				if arg == "git" {
					removeFound = true
					break
				}
			}
		}
		if !removeFound {
			t.Fatalf("expected remove command to contain package name 'git', got calls: %v", fr.Calls)
		}
	})

	t.Run("error on no manager detected", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 1}
		adapter := NewNativeAdapter("")

		err := adapter.Remove(context.Background(), fr, tool, mc)
		if err == nil {
			t.Fatal("expected error when no manager detected")
		}
	})
}

func TestNativeByManagerAdapterAvailable(t *testing.T) {
	t.Run("manager found on PATH", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 0}
		a := &NativeByManagerAdapter{managerName: "apt"}

		got := a.Available(context.Background(), fr)
		if !got {
			t.Fatal("expected true when manager is on PATH")
		}
		if len(fr.Calls) != 1 {
			t.Fatalf("expected 1 call, got %d", len(fr.Calls))
		}
		if fr.Calls[0].Name != "which" {
			t.Fatalf("expected 'which', got %q", fr.Calls[0].Name)
		}
	})

	t.Run("manager not found on PATH", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 1}
		a := &NativeByManagerAdapter{managerName: "nonexistent-mgr"}

		got := a.Available(context.Background(), fr)
		if got {
			t.Fatal("expected false when manager is not on PATH")
		}
		if len(fr.Calls) != 1 {
			t.Fatalf("expected 1 call, got %d", len(fr.Calls))
		}
	})

	t.Run("runner error returns false", func(t *testing.T) {
		fr := &run.FakeRunner{Err: fmt.Errorf("exec error")}
		a := &NativeByManagerAdapter{managerName: "apt"}

		got := a.Available(context.Background(), fr)
		if got {
			t.Fatal("expected false when runner errors")
		}
	})
}

func TestNativeByManagerAdapterImplementsRemover(t *testing.T) {
	a := &NativeByManagerAdapter{managerName: "apt"}
	if !a.CanRemove() {
		t.Fatal("NativeByManagerAdapter should implement Remover")
	}
	if !a.CanRemove() {
		t.Fatal("NativeByManagerAdapter.CanRemove should return true")
	}
}

func TestNativeByManagerAdapterRemoveDelegates(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	a := &NativeByManagerAdapter{managerName: "sh", rn: fr}
	mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
	tool := &config.Tool{Name: "git"}

	// Remove should not panic or return error — it delegates to NativeAdapter.Remove
	// which uses findClanByManager. Since "sh" isn't a real manager, it will fail
	// at clan resolution, but shouldn't panic or leave resources dangling.
	err := a.Remove(context.Background(), fr, tool, mc)
	if err == nil {
		t.Fatal("expected error for unknown manager 'sh'")
	}
	if err.Error() != "native(sh): no clan found for manager" {
		t.Fatalf("unexpected error: %v", err)
	}
}
func TestNativeByManagerAdapterCheck(t *testing.T) {
	t.Run("installed", func(t *testing.T) {
		fr := &dpkgSequenceRunner{results: []run.Result{dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		tool := &config.Tool{Name: "git"}
		if !a.Check(context.Background(), fr, tool, mc) {
			t.Fatal("expected true for installed package")
		}
	})
	t.Run("not installed", func(t *testing.T) {
		fr := &dpkgSequenceRunner{results: []run.Result{{ExitCode: 1}, dpkgQueryResult("dpkg", "install ok installed")}}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		if a.Check(context.Background(), fr, &config.Tool{Name: "git"}, mc) {
			t.Fatal("expected false for uninstalled package")
		}
	})
	t.Run("empty pkg returns false", func(t *testing.T) {
		fr := &dpkgSequenceRunner{}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{}}
		if a.Check(context.Background(), fr, &config.Tool{Name: "git"}, mc) {
			t.Fatal("expected false when pkg is empty")
		}
		if len(fr.calls) != 0 {
			t.Fatalf("expected 0 calls when pkg is empty, got %d", len(fr.calls))
		}
	})
	t.Run("unknown manager returns false", func(t *testing.T) {
		fr := &dpkgSequenceRunner{}
		a := &NativeByManagerAdapter{managerName: "nonexistent"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		if a.Check(context.Background(), fr, &config.Tool{Name: "git"}, mc) {
			t.Fatal("expected false for unknown manager")
		}
		if len(fr.calls) != 0 {
			t.Fatalf("expected 0 calls, got %d", len(fr.calls))
		}
	})
}

func TestNativeByManagerAdapterInstall(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fr := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("git", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		tool := &config.Tool{Name: "git"}

		err := a.Install(context.Background(), fr, tool, mc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// apt uses clan "debian" which has Name "apt" and sudo=true.
		// InstallCmd = ["apt-get", "install", "-y", "{pkg}"] → with sudo → ["sudo", "apt-get", "install", "-y", "git"]
		// replaceManagerBinary sees managerName "apt" == nm.Name "apt", so no change.
		if fr.calls[0].Name != "sudo" {
			t.Fatalf("expected 'sudo', got %q", fr.calls[0].Name)
		}
		wantArgs := []string{"apt-get", "install", "-y", "git"}
		if len(fr.calls[0].Args) != len(wantArgs) {
			t.Fatalf("expected args %v, got %v", wantArgs, fr.calls[0].Args)
		}
		for i, arg := range wantArgs {
			if fr.calls[0].Args[i] != arg {
				t.Fatalf("arg %d: expected %q, got %q", i, arg, fr.calls[0].Args[i])
			}
		}
	})

	t.Run("runner error", func(t *testing.T) {
		fr := &run.FakeRunner{Err: fmt.Errorf("test error")}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		tool := &config.Tool{Name: "git"}

		err := a.Install(context.Background(), fr, tool, mc)
		if err == nil {
			t.Fatal("expected error from runner failure")
		}
	})

	t.Run("non-zero exit", func(t *testing.T) {
		fr := &run.FakeRunner{ExitCode: 1, Stderr: "permission denied"}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		tool := &config.Tool{Name: "git"}

		err := a.Install(context.Background(), fr, tool, mc)
		if err == nil {
			t.Fatal("expected error for non-zero exit")
		}
	})

	t.Run("empty pkg returns error", func(t *testing.T) {
		fr := &run.FakeRunner{}
		a := &NativeByManagerAdapter{managerName: "apt"}
		mc := &config.MethodCandidate{Config: map[string]any{}}
		tool := &config.Tool{Name: "git"}

		err := a.Install(context.Background(), fr, tool, mc)
		if err == nil {
			t.Fatal("expected error when pkg is empty")
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("expected 0 calls when pkg is empty, got %d", len(fr.Calls))
		}
	})

	t.Run("unknown manager returns error", func(t *testing.T) {
		fr := &run.FakeRunner{}
		a := &NativeByManagerAdapter{managerName: "nonexistent"}
		mc := &config.MethodCandidate{Config: map[string]any{"pkg": "git"}}
		tool := &config.Tool{Name: "git"}

		err := a.Install(context.Background(), fr, tool, mc)
		if err == nil {
			t.Fatal("expected error for unknown manager")
		}
		if len(fr.Calls) != 0 {
			t.Fatalf("expected 0 calls, got %d", len(fr.Calls))
		}
	})
}

func TestNativeDeclaredFieldsGovernRuntimeCommands(t *testing.T) {
	mc := &config.MethodCandidate{Config: map[string]any{
		"pkg":           "fd",
		"pkg_overrides": map[string]any{"apt": "fd-find"},
	}}
	tool := &config.Tool{Name: "tool-name-must-not-win"}
	adapter := NewNativeAdapter("debian")

	assertUsesOverride := func(t *testing.T, calls []run.FakeCall) {
		t.Helper()
		found := false
		for _, call := range calls {
			for _, arg := range call.Args {
				if arg == "fd-find" {
					found = true
				}
				if arg == "fd" {
					t.Fatalf("runtime command used fallback pkg despite matching pkg_overrides: %s %v", call.Name, call.Args)
				}
			}
		}
		if !found {
			t.Fatalf("runtime command did not use matching pkg_overrides; calls: %v", calls)
		}
	}

	checkRunner := &dpkgSequenceRunner{results: []run.Result{dpkgQueryResult("fd-find", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	if !adapter.Check(context.Background(), checkRunner, tool, mc) {
		t.Fatal("Check should succeed with authoritative dpkg results")
	}
	assertUsesOverride(t, checkRunner.calls)

	availableRunner := &run.FakeRunner{ExitCode: 0}
	if !adapter.CheckAvailable(context.Background(), availableRunner, tool, mc) {
		t.Fatal("CheckAvailable should succeed with fake runner")
	}
	assertUsesOverride(t, availableRunner.Calls)

	installRunner := &dpkgSequenceRunner{results: []run.Result{{}, dpkgQueryResult("fd-find", "install ok installed"), dpkgQueryResult("dpkg", "install ok installed")}}
	if err := adapter.Install(context.Background(), installRunner, tool, mc); err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	assertUsesOverride(t, installRunner.calls)

	removeRunner := &run.FakeRunner{ExitCode: 0}
	if err := adapter.Remove(context.Background(), removeRunner, tool, mc); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}
	assertUsesOverride(t, removeRunner.Calls)
}

func TestWingetTypedSelectionAndDesiredState(t *testing.T) {
	a := &NativeByManagerAdapter{managerName: "winget"}
	mc := &config.MethodCandidate{Config: map[string]any{
		"pkg": "Git.Git", "version": "2.53.0", "source": "winget", "scope": "machine", "architecture": "x64", "installer_type": "msi",
	}}
	tool := &config.Tool{Name: "git"}

	install := &run.FakeRunner{}
	if err := a.Install(context.Background(), install, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(install.Calls) != 1 {
		t.Fatalf("install calls = %#v", install.Calls)
	}
	wantInstall := []string{"install", "--id", "Git.Git", "--exact", "--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity", "--version", "2.53.0", "--source", "winget", "--scope", "machine", "--architecture", "x64", "--installer-type", "msi"}
	if got := install.Calls[0].Args; !slices.Equal(got, wantInstall) {
		t.Fatalf("install args = %v, want %v", got, wantInstall)
	}

	check := &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.53.0 winget\n")}
	if !a.Check(context.Background(), check, tool, mc) {
		t.Fatal("Check should accept matching exact version")
	}
	wantCheck := []string{"list", "--id", "Git.Git", "--exact", "--accept-source-agreements", "--disable-interactivity", "--source", "winget"}
	if got := check.Calls[0].Args; !slices.Equal(got, wantCheck) {
		t.Fatalf("check args = %v, want %v", got, wantCheck)
	}

	drift := &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.52.0 winget\n")}
	if a.Check(context.Background(), drift, tool, mc) {
		t.Fatal("Check should reject version drift")
	}

	remove := &run.FakeRunner{}
	if err := a.Remove(context.Background(), remove, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	wantRemove := []string{"uninstall", "--id", "Git.Git", "--exact", "--silent", "--disable-interactivity", "--version", "2.53.0", "--source", "winget", "--scope", "machine"}
	if got := remove.Calls[0].Args; !slices.Equal(got, wantRemove) {
		t.Fatalf("remove args = %v, want %v", got, wantRemove)
	}
}

func TestWingetInstalledVersion(t *testing.T) {
	a := &NativeByManagerAdapter{managerName: "winget"}
	v, err := a.InstalledVersion(context.Background(), &run.FakeRunner{Stdout: wingetTestTable("Git Git.Git 2.53.0 winget\n")}, &config.Tool{Name: "git"}, &config.MethodCandidate{Config: map[string]any{"pkg": "Git.Git"}})
	if err != nil {
		t.Fatalf("InstalledVersion: %v", err)
	}
	if v != "2.53.0" {
		t.Fatalf("InstalledVersion = %q, want 2.53.0", v)
	}
}

// A completed manager process can still have an incomplete stdout capture.
// Neither success nor a nonzero exit status proves installed/absent in that case.
func TestNativeByManagerObserveIncompleteOutputIsUnknown(t *testing.T) {
	for _, manager := range []string{"brew", "winget", "port"} {
		for _, exit := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s_exit_%d", manager, exit), func(t *testing.T) {
				rn := &run.FakeRunner{
					ExitCode: exit,
					Stdout:   wingetTestTable("Git Git.Git 2.53.0 winget\n"),
					WaitErr:  errors.New("captured output incomplete"),
				}
				a := &NativeByManagerAdapter{managerName: manager}
				tool := &config.Tool{Name: "git"}
				mc := &config.MethodCandidate{Config: map[string]any{"pkg": "Git.Git"}}
				got, err := a.Observe(context.Background(), rn, tool, mc)
				if err != nil {
					t.Fatalf("Observe: %v", err)
				}
				if got.Presence != plan.PresenceUnknown {
					t.Fatalf("Observe presence = %q, want unknown", got.Presence)
				}
				if len(got.KnownFields) != 0 ||
					len(got.Resources) != 0 ||
					got.Identity != (plan.ObservedIdentity{}) {
					t.Fatalf("incomplete output supplied evidence: %+v", got)
				}
			})
		}
	}
}

func TestNativeByManagerCheckRejectsIncompleteOutput(t *testing.T) {
	for _, manager := range []string{"brew", "winget", "port"} {
		t.Run(manager, func(t *testing.T) {
			rn := &run.FakeRunner{
				Stdout:  wingetTestTable("Git Git.Git 2.53.0 winget\n"),
				WaitErr: errors.New("captured output incomplete"),
			}
			a := &NativeByManagerAdapter{managerName: manager}
			if a.Check(context.Background(), rn, &config.Tool{Name: "git"}, &config.MethodCandidate{Config: map[string]any{"pkg": "Git.Git"}}) {
				t.Fatal("Check returned true with incomplete output")
			}
		})
	}
}
