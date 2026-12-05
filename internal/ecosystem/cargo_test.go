package ecosystem

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

type cargoCredentialRunner struct {
	base run.FakeRunner
	envs []map[string]string
}

func (r *cargoCredentialRunner) Run(ctx context.Context, name string, args ...string) run.Result {
	result := r.base.Run(ctx, name, args...)
	if name == "cargo" && len(args) > 0 && args[0] == "metadata" {
		manifest := args[len(args)-1]
		result.Stdout = []byte(`{"packages":[{"name":"crate-name","manifest_path":` + strconv.Quote(filepath.Join(filepath.Dir(manifest), "crate", "Cargo.toml")) + `}]}`)
	}
	return result
}

func (r *cargoCredentialRunner) RunWithEnv(ctx context.Context, env map[string]string, sensitive []string, name string, args ...string) run.Result {
	copyEnv := make(map[string]string, len(env))
	for key, value := range env {
		copyEnv[key] = value
	}
	r.envs = append(r.envs, copyEnv)
	return r.base.RunWithEnv(ctx, env, sensitive, name, args...)
}

func (r *cargoCredentialRunner) LookPath(ctx context.Context, name string) bool {
	return r.base.LookPath(ctx, name)
}

func installCargoGoCandidate(ctx context.Context, runner run.Runner, adapter exec.AdapterV2, tool *config.Tool, method *config.MethodCandidate) error {
	intent, err := planner.BuildCandidateIntent(tool, method)
	if err != nil {
		return err
	}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	resolved, err := adapter.ResolvePlan(ctx, runner, tool, method, &intent)
	if err != nil {
		return err
	}
	return adapter.InstallResolved(ctx, runner, tool, method, resolved)
}

func TestCargoPkgFieldControlsInstallCheckAndRemove(t *testing.T) {
	ctx := context.Background()
	adapter := NewCargoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "cargo-package"}}

	installRunner := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	if err := installCargoGoCandidate(ctx, installRunner, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastCargoCall(t, installRunner, []string{"install", "cargo-package"})

	checkRunner := &run.FakeRunner{
		LookPaths: map[string]bool{"cargo": true},
		Stdout:    "cargo-package v1.2.3:\n    cargo-package\n",
	}
	observation, err := adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Package != "cargo-package" {
		t.Fatalf("Observe() = %#v, %v; want cargo-package present", observation, err)
	}
	assertLastCargoCall(t, checkRunner, []string{"install", "--list"})

	removeRunner := &run.FakeRunner{}
	if err := adapter.Remove(ctx, removeRunner, tool, mc); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	assertLastCargoCall(t, removeRunner, []string{"uninstall", "cargo-package"})
}

func TestCargoGitFieldControlsInstallSource(t *testing.T) {
	ctx := context.Background()
	adapter := NewCargoAdapter()
	tool := &config.Tool{Name: "tool-name"}
	mc := &config.MethodCandidate{
		Kind: "cargo",
		Config: map[string]any{
			"pkg": "crate-name",
			"git": "https://example.invalid/project.git",
		},
	}
	fr := &run.FakeRunner{}

	if err := installCargoGoCandidate(ctx, fr, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastCargoCall(t, fr, []string{"install", "--git", "https://example.invalid/project.git", "crate-name"})
}

func TestCargoGitFieldFallsBackToToolNameWhenPkgOmitted(t *testing.T) {
	ctx := context.Background()
	adapter := NewCargoAdapter()
	tool := &config.Tool{Name: "crate-name"}
	mc := &config.MethodCandidate{
		Kind:   "cargo",
		Config: map[string]any{"git": "https://example.invalid/project.git"},
	}
	fr := &run.FakeRunner{}

	if err := installCargoGoCandidate(ctx, fr, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	// In git mode an omitted pkg means cargo should select the repository's
	// package itself; do not manufacture a positional package from tool.Name.
	assertLastCargoCall(t, fr, []string{"install", "--git", "https://example.invalid/project.git"})
}

func TestCargoGitSecretPrefetchesAndInstallsLocalCheckout(t *testing.T) {
	const source = "https://example.invalid/private/repo.git"
	const credential = "cargo-runtime-secret" // #nosec G101 -- synthetic test credential
	runner := &cargoCredentialRunner{base: run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}}
	method := &config.MethodCandidate{
		Kind:      "cargo",
		SecretRef: &config.SecretReference{Provider: "env", Name: "PRIVATE_CARGO_TOKEN"},
		Config: map[string]any{
			"git": "https://example.invalid/private/repo.git", "rev": "abc123", "pkg": "crate-name",
			"features": []string{"tls", "json"}, "target": "x86_64-unknown-linux-musl",
		},
	}
	ctx := exec.WithGitCredential(context.Background(), credential)
	if err := installCargoGoCandidate(ctx, runner, NewCargoAdapter(), &config.Tool{Name: "crate-name"}, method); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(runner.envs) != 2 {
		t.Fatalf("credential env calls = %d, want clone and fetch only", len(runner.envs))
	}
	for _, env := range runner.envs {
		if env["GIT_CONFIG_VALUE_1"] != "Authorization: Bearer "+credential {
			t.Fatalf("git env missing scoped bearer credential: %#v", env)
		}
	}
	if len(runner.base.Calls) != 6 {
		t.Fatalf("calls = %#v, want lookup, clone, fetch, checkout, metadata, cargo", runner.base.Calls)
	}
	clone, fetch, checkout := runner.base.Calls[1], runner.base.Calls[2], runner.base.Calls[3]
	metadata, cargo := runner.base.Calls[4], runner.base.Calls[5]
	if clone.Name != "git" || !reflect.DeepEqual(clone.Args[:2], []string{"clone", "--no-checkout"}) || clone.Args[2] != source {
		t.Fatalf("clone call = %#v", clone)
	}
	if fetch.Name != "git" || !reflect.DeepEqual(fetch.Args[2:], []string{"fetch", "origin", "abc123"}) {
		t.Fatalf("fetch call = %#v", fetch)
	}
	if checkout.Name != "git" || !reflect.DeepEqual(checkout.Args[2:], []string{"checkout", "--detach", "FETCH_HEAD"}) {
		t.Fatalf("checkout call = %#v", checkout)
	}
	if metadata.Name != "cargo" || !reflect.DeepEqual(metadata.Args[:4], []string{"metadata", "--format-version", "1", "--no-deps"}) || metadata.Args[4] != "--manifest-path" || metadata.Args[5] != filepath.Join(clone.Args[3], "Cargo.toml") {
		t.Fatalf("metadata call = %#v, want metadata for authenticated checkout", metadata)
	}
	if cargo.Name != "cargo" || len(cargo.Args) < 4 || cargo.Args[0] != "install" || cargo.Args[1] != "--path" || !strings.HasPrefix(cargo.Args[2], filepath.Join(os.TempDir(), "depengine-cargo-")) || filepath.Base(cargo.Args[2]) != "crate" {
		t.Fatalf("cargo call = %#v, want install --path local checkout", cargo)
	}
	joined := strings.Join(cargo.Args, " ")
	for _, forbidden := range []string{source, credential, "--git"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("cargo argv leaked %q: %#v", forbidden, cargo.Args)
		}
	}
	if !strings.Contains(joined, "--features tls,json") || !strings.Contains(joined, "--target x86_64-unknown-linux-musl") {
		t.Fatalf("cargo options not preserved: %#v", cargo.Args)
	}
}

func TestCargoGitSecretRejectsUnsafeSourceBeforeGit(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   string
	}{
		{"http://example.invalid/private.git", "credential-free HTTPS"},
		{"https://user@example.invalid/private.git", "literal URL credentials are forbidden"},
		{"https://example.invalid/private.git?access_token=embedded", "sensitive query parameter"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			runner := &cargoCredentialRunner{base: run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}}
			method := &config.MethodCandidate{
				Kind: "cargo", SecretRef: &config.SecretReference{Provider: "env", Name: "TOKEN"},
				Config: map[string]any{"git": tc.source},
			}
			err := installCargoGoCandidate(exec.WithGitCredential(context.Background(), "runtime-token"), runner, NewCargoAdapter(), &config.Tool{Name: "crate"}, method)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("install error = %v, want %q", err, tc.want)
			}
			for _, call := range runner.base.Calls {
				if call.Name == "git" || call.Name == "cargo" {
					t.Fatalf("unsafe source reached subprocess: %#v", call)
				}
			}
		})
	}
}

func TestCargoInstalledVersionUsesPkgField(t *testing.T) {
	adapter := NewCargoAdapter()
	fr := &run.FakeRunner{Stdout: "crate-name v0.9.1:\n    crate-name\n"}
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "crate-name"}}

	got, err := adapter.InstalledVersion(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("InstalledVersion: %v", err)
	}
	if got != "0.9.1" {
		t.Fatalf("InstalledVersion = %q, want %q", got, "0.9.1")
	}
}

func assertLastCargoCall(t *testing.T, fr *run.FakeRunner, want []string) {
	t.Helper()
	for i := len(fr.Calls) - 1; i >= 0; i-- {
		if fr.Calls[i].Name == "cargo" {
			if !reflect.DeepEqual(fr.Calls[i].Args, want) {
				t.Fatalf("cargo argv = %#v, want %#v", fr.Calls[i].Args, want)
			}
			return
		}
	}
	t.Fatal("no cargo invocation recorded")
}

func TestCargoVersionControlsInstallAndCheck(t *testing.T) {
	ctx := context.Background()
	adapter := NewCargoAdapter()
	tool := &config.Tool{Name: "friendly-name"}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "crate-name", "version": "1.2.3"}}

	installRunner := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	if err := installCargoGoCandidate(ctx, installRunner, adapter, tool, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	assertLastCargoCall(t, installRunner, []string{"install", "--version", "1.2.3", "crate-name"})

	checkRunner := &run.FakeRunner{Stdout: "crate-name v1.2.3:\n    crate-name\n"}
	observation, err := adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Version != "1.2.3" {
		t.Fatalf("Observe() = %#v, %v; want version 1.2.3 present", observation, err)
	}
	checkRunner.Stdout = "crate-name v1.2.4:\n    crate-name\n"
	observation, err = adapter.Observe(ctx, checkRunner, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent || observation.Identity.Version != "1.2.4" {
		t.Fatalf("Observe() = %#v, %v; want drifted version 1.2.4 present", observation, err)
	}
}

func TestCargoRejectsGitAndVersionTogetherAtRuntime(t *testing.T) {
	adapter := NewCargoAdapter()
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
		"pkg": "crate-name", "git": "https://example.invalid/repo.git", "version": "1.2.3",
	}}
	if err := installCargoGoCandidate(context.Background(), &run.FakeRunner{}, adapter, &config.Tool{Name: "crate-name"}, mc); err == nil {
		t.Fatal("Install should reject cargo.git with cargo.version")
	}
}

func TestCargoRegistryControlsInstallSource(t *testing.T) {
	adapter := NewCargoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
		"pkg":      "crate-name",
		"registry": "corp",
		"version":  "1.2.3",
	}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "friendly"}, mc); err != nil {
		t.Fatal(err)
	}
	assertLastCargoCall(t, fr, []string{"install", "--registry", "corp", "--version", "1.2.3", "crate-name"})
}

func TestCargoGitRevisionSelection(t *testing.T) {
	for _, tc := range []struct {
		name, field, value, flag string
	}{
		{name: "branch", field: "branch", value: "next", flag: "--branch"},
		{name: "tag", field: "tag", value: "v1.2.3", flag: "--tag"},
		{name: "rev", field: "rev", value: "0123456789abcdef", flag: "--rev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := NewCargoAdapter()
			fr := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
			mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
				"git":    "https://example.invalid/repo.git",
				tc.field: tc.value,
			}}
			if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "friendly"}, mc); err != nil {
				t.Fatal(err)
			}
			assertLastCargoCall(t, fr, []string{"install", "--git", "https://example.invalid/repo.git", tc.flag, tc.value})
		})
	}
}

func TestCargoRevisionRequiresGitAtRuntime(t *testing.T) {
	adapter := NewCargoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{"pkg": "crate", "rev": "deadbeef"}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "crate"}, mc); err == nil {
		t.Fatal("Install should reject cargo.rev without cargo.git")
	}
}

func TestCargoRejectsMultipleGitRefsAtRuntime(t *testing.T) {
	adapter := NewCargoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
		"git": "https://example.invalid/repo.git", "tag": "v1", "rev": "deadbeef",
	}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "crate"}, mc); err == nil {
		t.Fatal("Install should reject multiple cargo git refs")
	}
}

func TestCargoTypedBuildAndTargetOptions(t *testing.T) {
	adapter := NewCargoAdapter()
	fr := &run.FakeRunner{LookPaths: map[string]bool{"cargo": true}}
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
		"pkg":                 "crate-name",
		"features":            []string{"tls", "json"},
		"no_default_features": true,
		"bins":                []string{"crate-cli", "crate-admin"},
		"target":              "x86_64-unknown-linux-musl",
		"root":                "~/.local/cargo-tools",
	}}
	if err := installCargoGoCandidate(context.Background(), fr, adapter, &config.Tool{Name: "friendly"}, mc); err != nil {
		t.Fatal(err)
	}
	root := config.ExpandHomeDir("~/.local/cargo-tools")
	assertLastCargoCall(t, fr, []string{
		"install",
		"--features", "tls,json",
		"--no-default-features",
		"--bin", "crate-cli",
		"--bin", "crate-admin",
		"--target", "x86_64-unknown-linux-musl",
		"--root", root,
		"crate-name",
	})
}

func TestCargoRootAndBinsParticipateInCheckAndRemove(t *testing.T) {
	adapter := NewCargoAdapter()
	root := config.ExpandHomeDir("~/.local/cargo-tools")
	mc := &config.MethodCandidate{Kind: "cargo", Config: map[string]any{
		"pkg":  "crate-name",
		"root": "~/.local/cargo-tools",
		"bins": []string{"crate-cli"},
	}}
	tool := &config.Tool{Name: "friendly"}

	check := &run.FakeRunner{Stdout: "crate-name v1.2.3:\n    crate-cli\n    other-bin\n"}
	observation, err := adapter.Observe(context.Background(), check, tool, mc)
	if err != nil || observation.Presence != plan.PresencePresent {
		t.Fatalf("Observe() = %#v, %v; want selected bin present", observation, err)
	}
	assertLastCargoCall(t, check, []string{"install", "--list", "--root", root})

	check.Stdout = "crate-name v1.2.3:\n    other-bin\n"
	observation, err = adapter.Observe(context.Background(), check, tool, mc)
	if err != nil || observation.Presence != plan.PresenceAbsent {
		t.Fatalf("Observe() = %#v, %v; want selected bin absent", observation, err)
	}

	remove := &run.FakeRunner{}
	if err := adapter.Remove(context.Background(), remove, tool, mc); err != nil {
		t.Fatal(err)
	}
	assertLastCargoCall(t, remove, []string{"uninstall", "--root", root, "crate-name"})
}
