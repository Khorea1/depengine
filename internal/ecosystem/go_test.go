package ecosystem

import (
	"context"
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

// goFixturePath mirrors the adapter's install target: `go install` produces
// name.exe on Windows. Fixtures must carry the suffix or Remove (correctly)
// deletes a different path.
func goFixturePath(binDir, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(binDir, name)
}

func TestGoObserveFindsInstallTargetOutsidePATH(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	tool := &config.Tool{Name: "gostr"}
	method := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "golang.org/x/tools/cmd/stringer"}}
	target := goFixturePath(binDir, "stringer")
	if err := os.WriteFile(target, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := NewGoAdapter()
	stubGoBuildInfo(adapter, &buildinfo.BuildInfo{
		Path: "golang.org/x/tools/cmd/stringer",
		Main: debug.Module{Version: "v0.1.0"},
	})
	observation, err := adapter.Observe(context.Background(), &run.FakeRunner{
		ResolvedPaths: map[string]string{target: target},
	}, tool, method)
	if err != nil {
		t.Fatal(err)
	}
	if observation.Presence != plan.PresencePresent || observation.Identity.Package != "golang.org/x/tools/cmd/stringer" {
		t.Fatalf("Observe() = %+v, want installed package from GOBIN", observation)
	}
	if observation.Identity.Version != "v0.1.0" {
		t.Fatalf("Observe() version = %q, want v0.1.0", observation.Identity.Version)
	}
}

func TestGoBinaryName(t *testing.T) {
	cases := []struct {
		importPath string
		want       string
	}{
		// Plain last-element import paths.
		{"github.com/junegunn/fzf", "fzf"},
		{"k8s.io/kubectl", "kubectl"},
		{"example.com/foo/bar", "bar"},
		{"simple", "simple"},
		// Multi-command repo layout: the binary is the element after /cmd/
		// (which is also the last element of the import path).
		{"golang.org/x/tools/cmd/stringer", "stringer"},
		{"golang.org/x/tools/cmd/goimports", "goimports"},
		{"github.com/foo/bar/cmd/baz", "baz"},
		{"example.com/project/cmd/parent/child", "child"},
		// Slop tolerance.
		{"", ""},
		{"/leading/trailing/", "trailing"},
	}
	for _, tc := range cases {
		if got := goBinaryName(tc.importPath); got != tc.want {
			t.Errorf("goBinaryName(%q) = %q, want %q", tc.importPath, got, tc.want)
		}
	}
}

func TestGoNestedCommandInstallObserveAndRemove(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	commandDir := filepath.Join(dir, "cmd", "parent", "child")
	if err := os.MkdirAll(commandDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		filepath.Join(dir, "go.mod"):         "module example.com/local\n\ngo 1.23\n",
		filepath.Join(commandDir, "main.go"): "package main\nfunc main() {}\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "install", "./cmd/parent/child")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOBIN="+binDir, "GOWORK=off", "GOPROXY=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go install: %v: %s", err, output)
	}
	t.Setenv("GOBIN", binDir)
	parent := goFixturePath(binDir, "parent")
	if err := os.WriteFile(parent, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	adapter := NewGoAdapter()
	tool := &config.Tool{Name: "child"}
	method := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.com/local/cmd/parent/child"}}
	runner := goV2Runner()
	target := goFixturePath(binDir, "child")
	runner.ResolvedPaths = map[string]string{target: target}
	observation, err := adapter.Observe(context.Background(), runner, tool, method)
	if err != nil || observation.Presence != plan.PresencePresent {
		t.Fatalf("Observe() = %#v, %v; want present", observation, err)
	}
	if err := adapter.Remove(context.Background(), goV2Runner(), tool, method); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(goFixturePath(binDir, "child")); !os.IsNotExist(err) {
		t.Fatalf("installed binary remains: %v", err)
	}
	if _, err := os.Stat(parent); err != nil {
		t.Fatalf("unrelated parent binary changed: %v", err)
	}
}

func TestGoAdapterCanRemove(t *testing.T) {
	if !NewGoAdapter().CanRemove() {
		t.Fatal("GoAdapter.CanRemove() should be true — go removal is supported via binary deletion")
	}
}

func TestGoAdapterRemoveDeletesBinaryFromGOBIN(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	// Explicit pkg config points at the import path; the binary that
	// `go install` produced is named after the /cmd/ element.
	binPath := goFixturePath(binDir, "stringer")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}

	a := NewGoAdapter()
	tool := &config.Tool{Name: "gostr"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "golang.org/x/tools/cmd/stringer"}}

	if err := a.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("binary %s still present after Remove (err=%v)", binPath, err)
	}
}

func TestGoAdapterRemoveFallsBackToToolNameAsImportPath(t *testing.T) {
	// `go = true` stores an empty pkg config; the import path then comes
	// from tool.Name (which in the schema is the import path itself).
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	binPath := goFixturePath(binDir, "fzf")
	if err := os.WriteFile(binPath, []byte("x"), 0700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}

	a := NewGoAdapter()
	tool := &config.Tool{Name: "github.com/junegunn/fzf"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": ""}}

	if err := a.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("binary %s still present after Remove (err=%v)", binPath, err)
	}
}

func TestGoBinDirUsesFirstGOPATHEntry(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", strings.Join([]string{first, second}, string(os.PathListSeparator)))

	got, err := goBinDir()
	if err != nil {
		t.Fatalf("goBinDir() error = %v", err)
	}
	want := filepath.Join(first, "bin")
	if got != want {
		t.Fatalf("goBinDir() = %q, want first GOPATH bin %q", got, want)
	}
}

func TestGoAdapterRemoveUsesGOPATHBinWhenGOBINUnset(t *testing.T) {
	gopath := t.TempDir()
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", gopath)
	binPath := goFixturePath(filepath.Join(gopath, "bin"), "fzf")
	if err := os.MkdirAll(filepath.Dir(binPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	a := NewGoAdapter()
	tool := &config.Tool{Name: "fzf"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "github.com/junegunn/fzf"}}

	if err := a.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("binary %s still present after Remove (err=%v)", binPath, err)
	}
}

func TestGoAdapterRemoveMissingBinaryIsIdempotent(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)

	a := NewGoAdapter()
	tool := &config.Tool{Name: "gostr"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "golang.org/x/tools/cmd/stringer"}}

	// Binary was never installed (or already removed) — must not error.
	if err := a.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove of missing binary should be a no-op, got %v", err)
	}
}

func TestGoAdapterRemoveRejectsUnresolvableImportPath(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)

	a := NewGoAdapter()
	tool := &config.Tool{Name: ""}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": ""}}

	if err := a.Remove(context.Background(), nil, tool, mc); err == nil {
		t.Fatal("Remove with empty import path should fail")
	}
}

func TestGoAdapterRemoveDoesNotTouchUnrelatedBinaries(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	unrelated := filepath.Join(binDir, "cargo")
	if err := os.WriteFile(unrelated, []byte("x"), 0700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}

	a := NewGoAdapter()
	tool := &config.Tool{Name: "gostr"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "golang.org/x/tools/cmd/stringer"}}

	if err := a.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated binary %s was affected by Remove: %v", unrelated, err)
	}
}

func TestGoPkgFieldControlsInstallAndCheck(t *testing.T) {
	ctx := context.Background()
	adapter := NewGoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.com/project/cmd/realbin"}}

	installRunner := &run.FakeRunner{LookPaths: map[string]bool{"go": true}}
	if err := installCargoGoCandidate(ctx, installRunner, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastGoCall(t, installRunner, []string{"install", "example.com/project/cmd/realbin@latest"})

	checkRunner := &run.FakeRunner{
		LookPaths: map[string]bool{"go": true, "realbin": true},
	}
	stubGoBuildInfo(adapter, &buildinfo.BuildInfo{
		Path: "example.com/project/cmd/realbin",
		Main: debug.Module{Version: "v1.2.3"},
	})
	observation, err := adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Package != "example.com/project/cmd/realbin" {
		t.Fatalf("Observe() = %#v, %v; want package present", observation, err)
	}
	assertGoLookup(t, checkRunner, "realbin")
}

func TestGoInstalledVersionUsesPkgField(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	adapter := NewGoAdapter()
	stubGoBuildInfo(adapter, &buildinfo.BuildInfo{
		Path: "example.com/project/cmd/realbin",
		Main: debug.Module{Version: "v1.2.3"},
	})
	fr := &run.FakeRunner{
		ResolvedPaths: map[string]string{
			goFixturePath(binDir, "realbin"): goFixturePath(binDir, "realbin"),
		},
	}
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.com/project/cmd/realbin"}}

	got, err := adapter.InstalledVersion(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("InstalledVersion: %v", err)
	}
	if got != "v1.2.3" {
		t.Fatalf("InstalledVersion = %q, want %q", got, "v1.2.3")
	}
	assertNoGoVersionCall(t, fr)
}

func TestGoModuleVersionFromBuildInfo(t *testing.T) {
	t.Parallel()
	info := &buildinfo.BuildInfo{
		Path: "example.com/project/cmd/realbin",
		Main: debug.Module{Version: "v1.2.3"},
	}
	got, err := goModuleVersionFromBuildInfo(info, "example.com/project/cmd/realbin")
	if err != nil {
		t.Fatalf("goModuleVersionFromBuildInfo() error = %v", err)
	}
	if got != "v1.2.3" {
		t.Fatalf("goModuleVersionFromBuildInfo() = %q, want %q", got, "v1.2.3")
	}
}

func TestGoModuleVersionFromBuildInfoRejectsWrongPackage(t *testing.T) {
	t.Parallel()
	info := &buildinfo.BuildInfo{
		Path: "example.com/other/cmd/realbin",
		Main: debug.Module{Version: "v9.9.9"},
	}
	if _, err := goModuleVersionFromBuildInfo(info, "example.com/project/cmd/realbin"); err == nil {
		t.Fatal("goModuleVersionFromBuildInfo() should reject mismatched package identity")
	}
}

func TestGoModuleVersionFromBuildInfoAllowsUnversioned(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"", "(devel)"} {
		info := &buildinfo.BuildInfo{
			Path: "example.com/project/cmd/realbin",
			Main: debug.Module{Version: version},
		}
		got, err := goModuleVersionFromBuildInfo(info, "example.com/project/cmd/realbin")
		if err != nil || got != "" {
			t.Fatalf("goModuleVersionFromBuildInfo(version=%q) = %q, %v; want empty version", version, got, err)
		}
	}
	if _, err := goModuleVersionFromBuildInfo(nil, "example.com/project/cmd/realbin"); err == nil {
		t.Fatal("goModuleVersionFromBuildInfo(nil) should fail")
	}
}

func TestGoPkgFieldControlsRemoveTarget(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	realBin := goFixturePath(binDir, "realbin")
	friendlyBin := goFixturePath(binDir, "friendly-name")
	if err := os.WriteFile(realBin, []byte("x"), 0700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	if err := os.WriteFile(friendlyBin, []byte("keep"), 0700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}

	adapter := NewGoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.com/project/cmd/realbin"}}
	if err := adapter.Remove(context.Background(), nil, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(realBin); !os.IsNotExist(err) {
		t.Fatalf("pkg-derived binary %s still present after Remove (err=%v)", realBin, err)
	}
	if _, err := os.Stat(friendlyBin); err != nil {
		t.Fatalf("tool-name binary %s should not be removed: %v", friendlyBin, err)
	}
}

func assertNoGoVersionCall(t *testing.T, fr *run.FakeRunner) {
	t.Helper()
	for _, call := range fr.Calls {
		if call.Name == "go" && len(call.Args) >= 2 && call.Args[0] == "version" && call.Args[1] == "-m" {
			t.Fatalf("unexpected go version inspection invocation: %#v", call)
		}
	}
}

func assertLastGoCall(t *testing.T, fr *run.FakeRunner, want []string) {
	t.Helper()
	for i := len(fr.Calls) - 1; i >= 0; i-- {
		if fr.Calls[i].Name == "go" || fr.Calls[i].Name == "realbin" {
			if !reflect.DeepEqual(fr.Calls[i].Args, want) {
				t.Fatalf("%s argv = %#v, want %#v", fr.Calls[i].Name, fr.Calls[i].Args, want)
			}
			return
		}
	}
	t.Fatal("no go-related invocation recorded")
}

func assertGoLookup(t *testing.T, fr *run.FakeRunner, want string) {
	t.Helper()
	for _, call := range fr.Calls {
		if call.Name == "which" && len(call.Args) == 1 && call.Args[0] == want {
			return
		}
	}
	t.Fatalf("no lookup recorded for %q; calls=%#v", want, fr.Calls)
}

func TestGoVersionControlsInstallAndCheck(t *testing.T) {
	ctx := context.Background()
	adapter := NewGoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{
		"pkg": "example.com/project/cmd/realbin", "version": "v1.2.3",
	}}

	installRunner := &run.FakeRunner{LookPaths: map[string]bool{"go": true}}
	if err := installCargoGoCandidate(ctx, installRunner, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastGoCall(t, installRunner, []string{"install", "example.com/project/cmd/realbin@v1.2.3"})

	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	checkRunner := &run.FakeRunner{
		LookPaths: map[string]bool{"go": true, "realbin": true},
	}
	info := stubGoBuildInfo(adapter, &buildinfo.BuildInfo{
		Path: "example.com/project/cmd/realbin",
		Main: debug.Module{Version: "v1.2.3"},
	})
	observation, err := adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Version != "v1.2.3" {
		t.Fatalf("Observe() = %#v, %v; want version v1.2.3 present", observation, err)
	}
	info.Main.Version = "v1.2.4"
	observation, err = adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Version != "v1.2.4" {
		t.Fatalf("Observe() = %#v, %v; want drifted version v1.2.4 present", observation, err)
	}
}

func TestGoObservePreservesExactVersionDrift(t *testing.T) {
	adapter := NewGoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	method := &config.MethodCandidate{Kind: "go", Config: map[string]any{
		"pkg": "example.com/project/cmd/realbin", "version": "v1.2.3",
	}}
	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)
	stubGoBuildInfo(adapter, &buildinfo.BuildInfo{
		Path: "example.com/project/cmd/realbin",
		Main: debug.Module{Version: "v1.2.4"},
	})
	runner := &run.FakeRunner{
		LookPaths: map[string]bool{"go": true, "realbin": true},
	}

	observation, err := adapter.Observe(context.Background(), runner, tool, method)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if observation.Presence != plan.PresencePresent || observation.Identity.Version != "v1.2.4" {
		t.Fatalf("observation = %+v, want present installed version v1.2.4", observation)
	}
	desired := plan.ResolvedIdentity{Package: "example.com/project/cmd/realbin", Version: "v1.2.3"}
	verification := plan.Reconcile(desired, observation)
	if verification.State != plan.StateDrifted || len(verification.Drift) != 1 || verification.Drift[0].Field != plan.FieldVersion {
		t.Fatalf("verification = %+v, want exact-version drift", verification)
	}
}

func TestGoLegacyPkgVersionSuffixIsNotDoubleSuffixed(t *testing.T) {
	adapter := NewGoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"go": true}}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.com/project/cmd/realbin@v1.2.3"}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "realbin"}, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastGoCall(t, fr, []string{"install", "example.com/project/cmd/realbin@v1.2.3"})
	if got := goBinaryName("example.com/project/cmd/realbin@v1.2.3"); got != "realbin" {
		t.Fatalf("goBinaryName versioned pkg = %q, want realbin", got)
	}
}

func TestGoRejectsPkgVersionSuffixAndVersionFieldTogether(t *testing.T) {
	adapter := NewGoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"go": true}}
	mc := &config.MethodCandidate{Kind: "go", Config: map[string]any{
		"pkg": "example.com/project/cmd/realbin@v1.2.3", "version": "v1.2.4",
	}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "realbin"}, mc); err == nil {
		t.Fatal("Install should reject duplicate Go version declarations")
	}
}
