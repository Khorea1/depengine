package contracttest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func TestSpecializedVerificationFieldProbes(t *testing.T) {
	t.Run("go package and exact version", func(t *testing.T) {
		adapter := ecosystem.NewGoAdapter()
		t.Run("pkg", func(t *testing.T) {
			target, pkgPath := goVersionedExecutable(t)
			runner := &specializedRunner{resolvedPaths: map[string]string{target: target}}
			methods := [2]*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": pkgPath}}, {Kind: "go", Config: map[string]any{"pkg": pkgPath + "-other"}}}
			requireProbeStates(t, adapter, runner, [2]plan.ResolvedIdentity{{Package: pkgPath}, {Package: pkgPath + "-other"}}, methods)
		})
		t.Run("version", func(t *testing.T) {
			target, pkgPath := goVersionedExecutable(t)
			runner := &specializedRunner{resolvedPaths: map[string]string{target: target}}
			methods := [2]*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": pkgPath, "version": "v1.2.3"}}, {Kind: "go", Config: map[string]any{"pkg": pkgPath, "version": "v2.0.0"}}}
			requireProbeStates(t, adapter, runner, [2]plan.ResolvedIdentity{{Package: pkgPath, Version: "v1.2.3"}, {Package: pkgPath, Version: "v2.0.0"}}, methods)
		})
	})

	t.Run("sdkman package and exact version", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("SDKMAN_DIR", "")
		for _, path := range []string{
			filepath.Join(home, ".sdkman", "candidates", "gradle", "current"),
			filepath.Join(home, ".sdkman", "candidates", "gradle", "8.7"),
		} {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		adapter := ecosystem.NewSDKManAdapter()
		for _, tc := range []struct {
			name         string
			a, b         map[string]any
			wantA, wantB plan.ResolvedIdentity
		}{
			{"pkg", map[string]any{"pkg": "gradle"}, map[string]any{"pkg": "maven"}, plan.ResolvedIdentity{Package: "gradle"}, plan.ResolvedIdentity{Package: "maven"}},
			{"version", map[string]any{"pkg": "gradle", "version": "8.7"}, map[string]any{"pkg": "gradle", "version": "8.8"}, plan.ResolvedIdentity{Package: "gradle", Version: "8.7"}, plan.ResolvedIdentity{Package: "gradle", Version: "8.8"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				methods := [2]*config.MethodCandidate{{Kind: "sdkman", Config: tc.a}, {Kind: "sdkman", Config: tc.b}}
				requireProbeStates(t, adapter, &verifyStateRunner{}, [2]plan.ResolvedIdentity{tc.wantA, tc.wantB}, methods)
			})
		}
	})

	t.Run("asdf package and exact version", func(t *testing.T) {
		adapter := ecosystem.NewAsdfAdapter()
		for _, tc := range []struct {
			name         string
			a, b         map[string]any
			wantA, wantB plan.ResolvedIdentity
			responses    map[string]string
		}{
			{"pkg", map[string]any{"pkg": "nodejs"}, map[string]any{"pkg": "ruby"}, plan.ResolvedIdentity{Package: "nodejs"}, plan.ResolvedIdentity{Package: "ruby"}, map[string]string{"asdf list nodejs": "20.1.0\n", "asdf list ruby": "", "mise ls nodejs --installed --json": "[]", "mise ls ruby --installed --json": "[]"}},
			{"version", map[string]any{"pkg": "nodejs", "version": "20.1.0"}, map[string]any{"pkg": "nodejs", "version": "22.0.0"}, plan.ResolvedIdentity{Package: "nodejs", Version: "20.1.0"}, plan.ResolvedIdentity{Package: "nodejs", Version: "22.0.0"}, map[string]string{"asdf list nodejs": "20.1.0\n", "mise ls nodejs --installed --json": "[]"}},
			{"backend", map[string]any{"pkg": "can1357/oh-my-pi", "backend": "github"}, map[string]any{"pkg": "can1357/oh-my-pi", "backend": "cargo"}, plan.ResolvedIdentity{Package: "can1357/oh-my-pi", Source: "github"}, plan.ResolvedIdentity{Package: "can1357/oh-my-pi", Source: "cargo"}, map[string]string{"mise ls github:can1357/oh-my-pi --installed --json": `[{"version":"1.2.3","installed":true}]`, "mise ls cargo:can1357/oh-my-pi --installed --json": `[]`}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				runner := &verifyStateRunner{responses: tc.responses}
				methods := [2]*config.MethodCandidate{{Kind: "asdf", Config: tc.a}, {Kind: "asdf", Config: tc.b}}
				requireProbeStates(t, adapter, runner, [2]plan.ResolvedIdentity{tc.wantA, tc.wantB}, methods)
			})
		}
	})

	t.Run("nix package and source", func(t *testing.T) {
		const profile = `{"version":3,"elements":{"demo":{"active":true,"attrPath":"legacyPackages.x86_64-linux.demo-a","originalUrl":"flake:nixpkgs","url":"github:NixOS/nixpkgs/abc"}}}`
		adapter := ecosystem.NewNixAdapter()
		for _, tc := range []struct {
			name         string
			a, b         map[string]any
			wantA, wantB plan.ResolvedIdentity
		}{
			{"pkg", map[string]any{"pkg": "demo-a"}, map[string]any{"pkg": "demo-b"}, plan.ResolvedIdentity{Package: "demo-a", Source: "nixpkgs"}, plan.ResolvedIdentity{Package: "demo-b", Source: "nixpkgs"}},
			{"source", map[string]any{"pkg": "demo-a", "source": "nixpkgs"}, map[string]any{"pkg": "demo-a", "source": "github:example/other"}, plan.ResolvedIdentity{Package: "demo-a", Source: "nixpkgs"}, plan.ResolvedIdentity{Package: "demo-a", Source: "github:example/other"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				runner := &verifyStateRunner{defaultResponse: profile}
				methods := [2]*config.MethodCandidate{{Kind: "nix", Config: tc.a}, {Kind: "nix", Config: tc.b}}
				requireProbeStates(t, adapter, runner, [2]plan.ResolvedIdentity{tc.wantA, tc.wantB}, methods)
			})
		}
	})

	t.Run("aur package", func(t *testing.T) {
		runner := &verifyStateRunner{exitCodes: map[string]int{"paru -Qi demo-b": 1}, stderr: map[string]string{"paru -Qi demo-b": "error: package 'demo-b' was not found"}}
		methods := [2]*config.MethodCandidate{{Kind: "aur", Config: map[string]any{"pkg": "demo-a"}}, {Kind: "aur", Config: map[string]any{"pkg": "demo-b"}}}
		requireProbeStates(t, ecosystem.NewAURAdapter("paru"), runner, [2]plan.ResolvedIdentity{{Package: "demo-a"}, {Package: "demo-b"}}, methods)
	})

	t.Run("pacstall package", func(t *testing.T) {
		runner := &verifyStateRunner{exitCodes: map[string]int{"pacstall -Ci demo-b": 1}, stderr: map[string]string{"pacstall -Ci demo-b": "Package is not installed"}}
		methods := [2]*config.MethodCandidate{{Kind: "pacstall", Config: map[string]any{"pkg": "demo-a"}}, {Kind: "pacstall", Config: map[string]any{"pkg": "demo-b"}}}
		requireProbeStates(t, ecosystem.NewPacstallAdapter(), runner, [2]plan.ResolvedIdentity{{Package: "demo-a"}, {Package: "demo-b"}}, methods)
	})

	t.Run("yarn berry package", func(t *testing.T) {
		const check = `yarn node -e try { require.resolve(process.argv[1]); console.log("depengine:present") } catch(e) { if (e.code !== "MODULE_NOT_FOUND") throw e; console.log("depengine:absent") }`
		runner := &verifyStateRunner{responses: map[string]string{check + " demo-a": "depengine:present", check + " demo-b": "depengine:absent"}}
		methods := [2]*config.MethodCandidate{{Kind: "yarn-berry", Config: map[string]any{"pkg": "demo-a"}}, {Kind: "yarn-berry", Config: map[string]any{"pkg": "demo-b"}}}
		requireProbeStates(t, ecosystem.NewYarnBerryAdapter(), runner, [2]plan.ResolvedIdentity{{Package: "demo-a"}, {Package: "demo-b"}}, methods)
	})

	t.Run("snap package", func(t *testing.T) {
		runner := &verifyStateRunner{responses: map[string]string{"snap list --color=never --unicode=never": "Name Version Rev Tracking Publisher Notes\ndemo-a 1 1 latest/stable store -\n"}}
		adapter := ecosystem.NewBaseAdapter(ecosystem.Configs["snap"])
		methods := [2]*config.MethodCandidate{{Kind: "snap", Config: map[string]any{"pkg": "demo-a"}}, {Kind: "snap", Config: map[string]any{"pkg": "demo-b"}}}
		requireProbeStates(t, adapter, runner, [2]plan.ResolvedIdentity{{Package: "demo-a"}, {Package: "demo-b"}}, methods)
	})
}

type specializedRunner struct {
	resolvedPaths map[string]string
}

func (r *specializedRunner) LookPath(context.Context, string) bool { return false }

func (r *specializedRunner) ResolvePath(_ context.Context, name string) (string, bool) {
	path, ok := r.resolvedPaths[name]
	return path, ok
}

func (r *specializedRunner) Run(context.Context, string, ...string) run.Result {
	return run.Result{ExitCode: 1}
}

// goVersionedExecutable builds a real Go binary whose embedded main-module
// version is v1.2.3. The package lives in a dependency module required by a
// throwaway build module, which is how `go build` records a concrete version
// without a network module proxy.
func goVersionedExecutable(t *testing.T) (target, pkgPath string) {
	t.Helper()
	const (
		modulePath = "example.org/tool"
		version    = "v1.2.3"
		cmdName    = "tool-a"
	)
	moduleDir := t.TempDir()
	cmdDir := filepath.Join(moduleDir, "cmd", cmdName)
	if err := os.MkdirAll(cmdDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module "+modulePath+"\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	buildDir := t.TempDir()
	buildMod := "module depengine.test/contractfixture\n\ngo 1.27\n\nrequire " + modulePath + " " + version +
		"\n\nreplace " + modulePath + " => " + strconv.Quote(filepath.ToSlash(moduleDir)) + "\n"
	if err := os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte(buildMod), 0o600); err != nil {
		t.Fatal(err)
	}

	name := cmdName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	target = filepath.Join(binDir, name)
	res := (run.OSExecRunner{}).RunInDir(context.Background(), buildDir, "go", "build", "-mod=mod", "-o", target, modulePath+"/cmd/"+cmdName)
	if err := run.CheckResult(res, "build contract fixture"); err != nil {
		t.Fatal(err)
	}
	return target, modulePath + "/cmd/" + cmdName
}
