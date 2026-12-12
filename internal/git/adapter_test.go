package git

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

type credentialRecordingRunner struct {
	*run.FakeRunner
	environments []map[string]string
}

func (r *credentialRecordingRunner) RunWithEnv(ctx context.Context, env map[string]string, _ []string, name string, args ...string) run.Result {
	copyEnv := make(map[string]string, len(env))
	for key, value := range env {
		copyEnv[key] = value
	}
	r.environments = append(r.environments, copyEnv)
	return r.Run(ctx, name, args...)
}

func (r *credentialRecordingRunner) RunWithEnvValidated(ctx context.Context, env map[string]string, sensitive []string, name string, validate run.OutputValidator, args ...string) run.Result {
	copyEnv := make(map[string]string, len(env))
	for key, value := range env {
		copyEnv[key] = value
	}
	r.environments = append(r.environments, copyEnv)
	if len(sensitive) != 1 || sensitive[0] != env["GIT_CONFIG_VALUE_1"][len("Authorization: Bearer "):] {
		return run.Result{Err: fmt.Errorf("unexpected sensitive values")}
	}
	runResult := r.Run(ctx, name, args...)
	if runResult.Err != nil || runResult.ExitCode != 0 {
		return run.Result{Err: fmt.Errorf("sensitive subprocess execution failed"), ExitCode: runResult.ExitCode}
	}
	stdout, err := validate(runResult.Stdout)
	if err != nil {
		return run.Result{Err: fmt.Errorf("subprocess output validation failed"), ExitCode: 1}
	}
	return run.Result{Stdout: stdout}
}

func TestGitResolvePrivateBranchWithValidatedLoggingRunner(t *testing.T) {
	const credential = "private-git-token-sentinel"
	const revision = "0123456789abcdef0123456789abcdef01234567"
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	inner := &credentialRecordingRunner{FakeRunner: &run.FakeRunner{Stdout: revision + "\trefs/heads/main\n"}}
	runner := run.NewLoggingRunner(inner, logger)
	method := &config.MethodCandidate{
		Kind:      "git",
		Config:    map[string]any{"url": "https://code.example.test/private/repo.git", "branch": "main"},
		SecretRef: &config.SecretReference{Provider: "env", Name: "TOKEN"},
	}
	ctx := exec.WithGitCredential(context.Background(), credential)
	intent := plan.New("private-tool", "git", true)
	resolved, err := NewGitAdapter().ResolvePlan(ctx, runner, &config.Tool{Name: "private-tool"}, method, &intent)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Identity.Revision != revision {
		t.Fatalf("revision = %q, want %q", resolved.Identity.Revision, revision)
	}
	if len(inner.environments) != 1 || inner.environments[0]["GIT_CONFIG_VALUE_1"] != "Authorization: Bearer "+credential {
		t.Fatalf("Git credential environment = %#v", inner.environments)
	}
	if strings.Contains(logs.String(), credential) {
		t.Fatalf("credential leaked into logs: %s", logs.String())
	}
	if len(inner.Calls) != 1 || strings.Contains(strings.Join(inner.Calls[0].Args, " "), credential) {
		t.Fatalf("credential appeared in command args: %+v", inner.Calls)
	}
}

func TestGitInvalidManagedPathDoesNotFallBackToCheckout(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	method := &config.MethodCandidate{Kind: "git", Config: map[string]any{
		"managed_paths": []any{"relative/path"},
		"extract_to":    dir,
	}}
	adapter := NewGitAdapter()
	ctx := context.Background()
	runner := &run.FakeRunner{}
	if adapter.Check(ctx, runner, &config.Tool{Name: "demo"}, method) {
		t.Fatal("invalid managed path fell back to checkout presence")
	}
	if _, err := adapter.Observe(ctx, runner, &config.Tool{Name: "demo"}, method); err == nil {
		t.Fatal("invalid managed path was treated as an observation")
	}
}

func TestGitAdapterAvailable(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()

	if !adapter.Available(context.Background(), fr) {
		t.Fatal("Available should be true when git is on PATH")
	}

	if len(fr.Calls) != 1 || fr.Calls[0].Name != "which" {
		t.Fatalf("expected LookPath for git, got %v", fr.Calls)
	}
}

func TestGitAdapterAvailableMissing(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 1}
	adapter := NewGitAdapter()

	if adapter.Available(context.Background(), fr) {
		t.Fatal("Available should be false when which returns non-zero")
	}
}

func TestGitAdapterKind(t *testing.T) {
	if NewGitAdapter().Kind() != "git" {
		t.Fatalf("Kind() = %q, want 'git'", NewGitAdapter().Kind())
	}
}

func TestGitAdapterCheckViaExtractTo(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	fr := &run.FakeRunner{}
	adapter := NewGitAdapter()
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir}}

	if !adapter.Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should be true when extract_to/.git exists")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("filesystem check executed commands: %+v", fr.Calls)
	}
}

func TestGitAdapterCheckRejectsFileAsGitDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".git"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if NewGitAdapter().Check(context.Background(), &run.FakeRunner{}, nil, &config.MethodCandidate{Config: map[string]any{"extract_to": dir}}) {
		t.Fatal("Check should be false when .git is not a directory")
	}
}

func TestGitAdapterCheckViaBinary(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	// extract_to not present, binary present.
	mc := &config.MethodCandidate{Config: map[string]any{"binary": "somebin"}}

	if !adapter.Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should be true when binary is on PATH")
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Name != "which" {
		t.Fatalf("expected LookPath for binary, got %+v", fr.Calls)
	}
}

func TestGitAdapterCheckNotFound(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 1}
	adapter := NewGitAdapter()
	mc := &config.MethodCandidate{Config: map[string]any{}}

	if adapter.Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should be false when nothing found")
	}
}

func TestGitAdapterInstallGeneratesCloneCommand(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url": "https://github.com/user/repo.git",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Check that git clone was called with depth and url.
	if len(fr.Calls) < 1 {
		t.Fatal("expected at least 1 call to git")
	}
	call := fr.Calls[0]
	if call.Name != "git" {
		t.Fatalf("expected 'git', got %q", call.Name)
	}
	if len(call.Args) < 4 || call.Args[0] != "clone" || call.Args[1] != "--depth" {
		t.Fatalf("expected 'git clone --depth ...', got %v", call.Args)
	}
}

func TestGitAdapterRejectsEmbeddedCredentialsBeforeClone(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://secret-token@example.com/repo.git",
	}}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err == nil {
		t.Fatal("expected embedded credentials to be rejected")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("error leaked credential: %v", err)
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("credential-bearing URL reached subprocess argv: %+v", fr.Calls)
	}
}

func TestGitSecretRefUsesScopedEnvironmentForAllNetworkOperations(t *testing.T) {
	const credential = "git-secret-sentinel"
	runner := &credentialRecordingRunner{FakeRunner: &run.FakeRunner{ExitCode: 0}}
	var logs bytes.Buffer
	loggedRunner := run.NewLoggingRunner(runner, slog.New(slog.NewTextHandler(&logs, nil)))
	method := &config.MethodCandidate{
		SecretRef: &config.SecretReference{Provider: "env", Name: "GIT_TOKEN"},
		Config: map[string]any{
			"url":        "https://Code.Example.test/org/repo.git",
			"rev":        "deadbeef",
			"submodules": true,
			"build":      map[string]any{"run": []any{"make"}},
		},
	}
	ctx := exec.WithGitCredential(context.Background(), credential)
	if err := NewGitAdapter().Install(ctx, loggedRunner, &config.Tool{Name: "private"}, method); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if got, want := len(runner.environments), 3; got != want {
		t.Fatalf("credential environment calls = %d, want clone/fetch/submodule (%d); calls=%+v", got, want, runner.Calls)
	}
	for i, env := range runner.environments {
		if env["GIT_CONFIG_COUNT"] != "4" || env["GIT_CONFIG_KEY_0"] != "http.https://code.example.test/.extraHeader" || env["GIT_CONFIG_VALUE_0"] != "" {
			t.Fatalf("environment %d is not scoped to the HTTPS origin: %+v", i, env)
		}
		if env["GIT_CONFIG_KEY_1"] != "http.https://code.example.test/.extraHeader" || env["GIT_CONFIG_VALUE_1"] != "Authorization: Bearer "+credential {
			t.Fatalf("environment %d has no scoped Bearer header: %+v", i, env)
		}
		if env["GIT_CONFIG_KEY_2"] != "http.https://code.example.test/.followRedirects" || env["GIT_CONFIG_VALUE_2"] != "false" {
			t.Fatalf("environment %d does not block credential forwarding through redirects: %+v", i, env)
		}
		if env["GIT_CONFIG_KEY_3"] != "credential.https://code.example.test/.helper" || env["GIT_CONFIG_VALUE_3"] != "" {
			t.Fatalf("environment %d does not disable ambient helpers for the explicit origin: %+v", i, env)
		}
	}
	if len(runner.Calls) != 5 || runner.Calls[2].Args[2] != "checkout" || runner.Calls[3].Name != "git" || runner.Calls[4].Name != "make" {
		t.Fatalf("expected authenticated clone/fetch/submodule with local checkout and unauthenticated build, calls=%+v", runner.Calls)
	}
	for _, call := range runner.Calls {
		if strings.Contains(strings.Join(call.Args, " "), credential) {
			t.Fatalf("credential appeared in argv: %+v", call)
		}
	}
	if strings.Contains(logs.String(), credential) {
		t.Fatalf("credential appeared in subprocess logs: %s", logs.String())
	}
}

func TestGitSecretRefFailsClosedWithoutCredentialOrHTTPSURL(t *testing.T) {
	for _, tt := range []struct {
		name string
		url  string
		ctx  context.Context
	}{
		{name: "missing runtime credential", url: "https://example.test/repo.git", ctx: context.Background()},
		{name: "http", url: "http://example.test/repo.git", ctx: exec.WithGitCredential(context.Background(), "token")},
		{name: "ssh", url: "ssh://git@example.test/repo.git", ctx: exec.WithGitCredential(context.Background(), "token")},
		{name: "userinfo", url: "https://user@example.test/repo.git", ctx: exec.WithGitCredential(context.Background(), "token")},
		{name: "sensitive query", url: "https://example.test/repo.git?access_token=bad", ctx: exec.WithGitCredential(context.Background(), "token")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &credentialRecordingRunner{FakeRunner: &run.FakeRunner{ExitCode: 0}}
			method := &config.MethodCandidate{
				SecretRef: &config.SecretReference{Provider: "env", Name: "GIT_TOKEN"},
				Config:    map[string]any{"url": tt.url},
			}
			err := NewGitAdapter().Install(tt.ctx, runner, &config.Tool{Name: "private"}, method)
			if err == nil {
				t.Fatal("Install() unexpectedly succeeded")
			}
			if len(runner.Calls) != 0 || len(runner.environments) != 0 {
				t.Fatalf("Git was invoked after fail-closed validation: calls=%+v", runner.Calls)
			}
			if strings.Contains(err.Error(), "token") || strings.Contains(err.Error(), "bad") {
				t.Fatalf("error leaked credential material: %v", err)
			}
		})
	}
}

func TestGitSecretRefRejectsLatestURLResolution(t *testing.T) {
	method := &config.MethodCandidate{
		SecretRef: &config.SecretReference{Provider: "env", Name: "GIT_TOKEN"},
		Config: map[string]any{
			"url": "https://example.test/releases/{latest}/repo.git",
		},
	}
	err := NewGitAdapter().Install(exec.WithGitCredential(context.Background(), "token"), &run.FakeRunner{ExitCode: 0}, &config.Tool{Name: "private"}, method)
	if err == nil || !strings.Contains(err.Error(), "secret_ref cannot be combined with {latest}") {
		t.Fatalf("Install() error = %v, want explicit {latest} rejection", err)
	}
}

func TestGitWithoutSecretRefKeepsRunnerCredentialBehavior(t *testing.T) {
	runner := &credentialRecordingRunner{FakeRunner: &run.FakeRunner{ExitCode: 0}}
	method := &config.MethodCandidate{Config: map[string]any{"url": "https://example.test/repo.git"}}
	if err := NewGitAdapter().Install(context.Background(), runner, &config.Tool{Name: "public"}, method); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(runner.environments) != 0 {
		t.Fatalf("credential-free Git install changed child environment: %+v", runner.environments)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "git" || runner.Calls[0].Args[0] != "clone" {
		t.Fatalf("calls = %+v, want ordinary git clone", runner.Calls)
	}
}

func TestGitAdapterInstallWithoutURL(t *testing.T) {
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{}}

	err := adapter.Install(context.Background(), nil, tool, mc)
	if err == nil {
		t.Fatal("expected error when no url configured, got nil")
	}
}

func TestGitAdapterInstallWithBuild(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url":   "https://github.com/user/repo.git",
			"build": "make install",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// First call: git clone.
	if len(fr.Calls) < 2 {
		t.Fatalf("expected 2 calls (git clone + sh -c), got %d", len(fr.Calls))
	}
	cloneCall := fr.Calls[0]
	if cloneCall.Name != "git" || cloneCall.Args[0] != "clone" {
		t.Fatalf("call 0: expected 'git clone', got %q %v", cloneCall.Name, cloneCall.Args)
	}

	// Second call: sh -c with build command in the clone directory.
	buildCall := fr.Calls[1]
	if buildCall.Name != "sh" {
		t.Fatalf("call 1: expected 'sh', got %q", buildCall.Name)
	}
	if len(buildCall.Args) != 2 || buildCall.Args[0] != "-c" {
		t.Fatalf("call 1: expected args ['-c', '...'], got %v", buildCall.Args)
	}
	if buildCall.Args[1] != "make install" {
		t.Fatalf("build command = %q, want %q", buildCall.Args[1], "make install")
	}
	if buildCall.Dir == "" {
		t.Fatal("build command should run in the clone directory")
	}
}

func TestGitAdapterInstallWithPortableBuild(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":   "https://github.com/user/repo.git",
		"build": map[string]any{"run": []any{"go", "build", "./cmd/tool"}},
	}}

	if err := adapter.Install(context.Background(), fr, tool, mc); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	call := fr.Calls[1]
	if call.Name != "go" || strings.Join(call.Args, " ") != "build ./cmd/tool" || call.Dir == "" {
		t.Fatalf("portable build call = %+v", call)
	}
}

func TestGitAdapterInstallWithPortableBuildSteps(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://github.com/user/repo.git",
		"build": []any{
			map[string]any{"run": []any{"make"}},
			map[string]any{"run": []any{"make", "install"}},
		},
	}}

	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "mytool"}, mc); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fr.Calls) != 3 || fr.Calls[1].Name != "make" || fr.Calls[2].Name != "make" {
		t.Fatalf("build calls = %+v", fr.Calls)
	}
	if fr.Calls[1].Dir == "" || fr.Calls[1].Dir != fr.Calls[2].Dir {
		t.Fatalf("build steps should share clone directory: %+v", fr.Calls[1:])
	}
}

func TestGitAdapterInstallWithShellSyntaxBuild(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url":   "https://github.com/user/repo.git",
			"build": "make && sudo make install",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fr.Calls) < 2 {
		t.Fatalf("expected 2 calls, got %d", len(fr.Calls))
	}

	buildCall := fr.Calls[1]
	if buildCall.Name != "sh" || buildCall.Args[0] != "-c" {
		t.Fatalf("expected 'sh -c ...', got %q %v", buildCall.Name, buildCall.Args)
	}

	// Verify shell operators are preserved inside the sh -c string.
	cmd := buildCall.Args[1]
	if !strings.Contains(cmd, "&&") {
		t.Fatalf("build command should contain '&&', got: %q", cmd)
	}
	if !strings.Contains(cmd, "sudo") {
		t.Fatalf("build command should contain 'sudo', got: %q", cmd)
	}
}

func TestGitAdapterInstallWithBuildFails(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 1, Stderr: "compilation error"}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url":   "https://github.com/user/repo.git",
			"build": "make",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err == nil {
		t.Fatal("expected error on build failure, got nil")
	}
	if !strings.Contains(err.Error(), "compilation error") {
		t.Fatalf("error should contain stderr, got: %v", err)
	}
}

func TestGitAdapterInstallResolvesLatestNonGitHub(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url": "https://gitlab.com/user/repo/-/archive/{latest}/archive.tar.gz",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fr.Calls) < 1 {
		t.Fatal("expected at least 1 call to git")
	}
	call := fr.Calls[0]
	if call.Name != "git" || call.Args[0] != "clone" {
		t.Fatalf("expected 'git clone', got %q %v", call.Name, call.Args)
	}

	// Verify {latest} was resolved to the tag "latest" and passed as --branch.
	var foundBranch bool
	for i, arg := range call.Args {
		if arg == "--branch" && i+1 < len(call.Args) {
			if call.Args[i+1] != "latest" {
				t.Fatalf("expected --branch 'latest', got %q", call.Args[i+1])
			}
			foundBranch = true
		}
	}
	if !foundBranch {
		t.Fatal("expected --branch argument in clone args")
	}

	// Verify the clone URL does not contain {latest}.
	urlFound := false
	for _, arg := range call.Args {
		if strings.Contains(arg, "gitlab.com") {
			if strings.Contains(arg, "{latest}") {
				t.Fatalf("URL still contains unresolved {latest}: %q", arg)
			}
			urlFound = true
		}
	}
	if !urlFound {
		t.Fatal("no URL argument found in clone args")
	}
}

func TestGitAdapterInstallPreservesURLWithoutLatest(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			"url": "https://github.com/user/repo.git",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fr.Calls) < 1 {
		t.Fatal("expected at least 1 call to git")
	}
	call := fr.Calls[0]
	// Verify the original URL is passed through unchanged.
	urlFound := false
	for _, arg := range call.Args {
		if arg == "https://github.com/user/repo.git" {
			urlFound = true
			break
		}
	}
	if !urlFound {
		t.Fatalf("expected original URL in clone args, got %v", call.Args)
	}
}

func TestGitAdapterCanRemove(t *testing.T) {
	adapter := NewGitAdapter()
	if !adapter.CanRemove() {
		t.Fatal("GitAdapter should implement Remover and CanRemove should return true")
	}
}

func TestGitAdapterRemoveWithoutExtractTo(t *testing.T) {
	fr := &run.FakeRunner{}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{},
	}

	err := adapter.Remove(context.Background(), fr, tool, mc)
	if err == nil {
		t.Fatal("expected error removing without extract_to")
	}
	if !strings.Contains(err.Error(), "remove not supported without extract_to") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestGitAdapterRemoveSharedDirWithBinary(t *testing.T) {
	fr := &run.FakeRunner{}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}

	// Setup temporary shared-like directory
	tempDir := t.TempDir()
	sharedDir := filepath.Join(tempDir, "bin")
	if err := os.MkdirAll(sharedDir, 0o700); err != nil {
		t.Fatalf("failed to create temp bin dir: %v", err)
	}

	binaryName := "mytool"
	binaryPath := filepath.Join(sharedDir, binaryName)
	if err := os.WriteFile(binaryPath, []byte("binary data"), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatalf("failed to write dummy binary: %v", err)
	}

	mc := &config.MethodCandidate{
		Config: map[string]any{
			"extract_to": sharedDir,
			"binary":     binaryName,
		},
	}

	err := adapter.Remove(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The binary should be deleted
	if _, err := os.Stat(binaryPath); !os.IsNotExist(err) {
		t.Fatal("binary file should have been deleted")
	}

	// The shared directory should NOT be deleted
	if _, err := os.Stat(sharedDir); os.IsNotExist(err) {
		t.Fatal("shared directory itself should NOT have been deleted")
	}
}

func TestGitAdapterRemoveSharedDirWithoutBinary(t *testing.T) {
	fr := &run.FakeRunner{}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}

	tempDir := t.TempDir()
	sharedDir := filepath.Join(tempDir, "bin")
	if err := os.MkdirAll(sharedDir, 0o700); err != nil {
		t.Fatalf("failed to create temp bin dir: %v", err)
	}

	mc := &config.MethodCandidate{
		Config: map[string]any{
			"extract_to": sharedDir,
		},
	}

	err := adapter.Remove(context.Background(), fr, tool, mc)
	if err == nil {
		t.Fatal("expected error removing shared dir without binary")
	}
	if !strings.Contains(err.Error(), "shared directory and binary is not configured") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestGitAdapterRemovePrivateDir(t *testing.T) {
	fr := &run.FakeRunner{}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}

	tempDir := t.TempDir()
	privateDir := filepath.Join(tempDir, "mytool-private-dir")
	if err := os.MkdirAll(privateDir, 0o700); err != nil {
		t.Fatalf("failed to create private dir: %v", err)
	}

	binaryPath := filepath.Join(privateDir, "mytool")
	if err := os.WriteFile(binaryPath, []byte("data"), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatalf("failed to write dummy file: %v", err)
	}

	mc := &config.MethodCandidate{
		Config: map[string]any{
			"extract_to": privateDir,
		},
	}

	err := adapter.Remove(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The entire directory should be deleted
	if _, err := os.Stat(privateDir); !os.IsNotExist(err) {
		t.Fatal("private directory should have been deleted")
	}
}

func TestIsSharedDir(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		// Root and current directory are always shared.
		{"/", true},
		{".", true},
		// Common shared directories.
		{"/bin", true},
		{"/usr/bin", true},
		{"/usr/local/bin", true},
		{"/sbin", true},
		{"/usr/sbin", true},
		{"/usr/local/sbin", true},
		{"/opt", true},
		{"/usr", true},
		{"/usr/local", true},
		{"/lib", true},
		{"/usr/lib", true},
		{"/usr/local/lib", true},
		// Windows shared directories.
		{"C:\\Windows", true},
		{"C:\\Program Files", true},
		{"C:\\Program Files (x86)", true},
		// Directories ending in /bin or /sbin.
		{"/some/other/bin", true},
		{"/custom/sbin", true},
		{"/any/path/to/bin", true},
		// Non-shared directories.
		{"/home/user", false},
		{"/tmp", false},
		{"/var/lib", false},
		{"/usr/local/foo", false},
		// Cleaned versions should also match.
		{"/../", true},        // Cleaned to "/"
		{"/usr/../bin", true}, // Cleaned to "/bin"
	}
	for _, tt := range tests {
		got := isSharedDir(tt.path)
		if got != tt.want {
			t.Errorf("isSharedDir(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestGitAdapterInstallResolvesLatestTagInBranch(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewGitAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{
		Config: map[string]any{
			// GitHub-archive-style URL where {latest} is embedded in the path.
			"url": "https://example.com/repo/archive/refs/tags/{latest}.tar.gz",
		},
	}

	err := adapter.Install(context.Background(), fr, tool, mc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fr.Calls) < 1 {
		t.Fatal("expected at least 1 call to git")
	}
	call := fr.Calls[0]
	if call.Name != "git" || call.Args[0] != "clone" {
		t.Fatalf("expected 'git clone', got %q %v", call.Name, call.Args)
	}

	// Verify --branch contains just the tag, not the full URL.
	var branchTag string
	for i, arg := range call.Args {
		if arg == "--branch" && i+1 < len(call.Args) {
			branchTag = call.Args[i+1]
			break
		}
	}
	if branchTag == "" {
		t.Fatal("expected --branch argument in clone args")
	}
	if strings.Contains(branchTag, "example.com") || strings.Contains(branchTag, "/") {
		t.Fatalf("--branch should contain only the resolved tag, not a URL, got %q", branchTag)
	}
	if branchTag != "latest" {
		t.Fatalf("expected --branch 'latest', got %q", branchTag)
	}

	// Verify the clone URL is the base URL without {latest}.
	var cloneURL string
	for _, arg := range call.Args {
		if strings.Contains(arg, "example.com") {
			cloneURL = arg
			break
		}
	}
	if cloneURL == "" {
		t.Fatal("expected clone URL in args")
	}
	if strings.Contains(cloneURL, "{latest}") {
		t.Fatalf("clone URL should not contain {latest}: %q", cloneURL)
	}
}

type clonePopulatingRunner struct {
	calls []run.FakeCall
}

func (r *clonePopulatingRunner) Run(_ context.Context, name string, args ...string) run.Result {
	r.calls = append(r.calls, run.FakeCall{Name: name, Args: append([]string(nil), args...)})
	if name == "git" && len(args) > 0 && args[0] == "clone" {
		cloneDir := args[len(args)-1]
		artifactDir := filepath.Join(cloneDir, "dist")
		if err := os.MkdirAll(artifactDir, 0o700); err != nil {
			return run.Result{Err: err}
		}
		if err := os.WriteFile(filepath.Join(artifactDir, "tool"), []byte("artifact"), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
			return run.Result{Err: err}
		}
	}
	return run.Result{ExitCode: 0}
}

func TestGitAdapterDeclaredCloneFieldsGovernRuntimeCommand(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":    "https://example.test/team/tool.git",
		"branch": "release-1",
		"depth":  int64(7),
	}}

	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "different-name"}, mc); err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if len(fr.Calls) == 0 {
		t.Fatal("expected git clone call")
	}
	call := fr.Calls[0]
	if call.Name != "git" {
		t.Fatalf("clone executable = %q, want git", call.Name)
	}
	wantPrefix := []string{"clone", "--depth", "7", "--branch", "release-1", "https://example.test/team/tool.git"}
	if len(call.Args) < len(wantPrefix)+1 {
		t.Fatalf("clone args = %v, want prefix %v plus destination", call.Args, wantPrefix)
	}
	for i, want := range wantPrefix {
		if call.Args[i] != want {
			t.Fatalf("clone args[%d] = %q, want %q; full args: %v", i, call.Args[i], want, call.Args)
		}
	}
}

func TestGitAdapterArtifactAndExtractToGovernCopiedOutput(t *testing.T) {
	rn := &clonePopulatingRunner{}
	dst := t.TempDir()
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":        "https://example.test/team/tool.git",
		"artifact":   "dist/tool",
		"extract_to": dst,
	}}

	if err := NewGitAdapter().Install(context.Background(), rn, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "tool")) // #nosec G304 -- fixture-controlled path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatalf("configured artifact was not copied to extract_to: %v", err)
	}
	if string(got) != "artifact" {
		t.Fatalf("copied artifact = %q, want %q", got, "artifact")
	}
}

func TestGitAdapterManagedPathsGovernCheckAndRemove(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "owned-a")
	second := filepath.Join(root, "owned-b")
	for _, path := range []string{first, second} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mc := &config.MethodCandidate{Config: map[string]any{
		"managed_paths": []any{first, second},
	}}
	adapter := NewGitAdapter()
	if !adapter.Check(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "tool"}, mc) {
		t.Fatal("Check should require all configured managed_paths to exist")
	}
	if err := adapter.Remove(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("managed path %q still exists after Remove", path)
		}
	}
}

func TestGitAdapterExplicitTagUsesCloneBranch(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://example.test/repo.git",
		"tag": "v1.2.3",
	}}
	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatal(err)
	}
	call := fr.Calls[0]
	wantPrefix := []string{"clone", "--depth", "1", "--branch", "v1.2.3", "https://example.test/repo.git"}
	if len(call.Args) < len(wantPrefix) || !reflect.DeepEqual(call.Args[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("clone argv=%v want prefix=%v", call.Args, wantPrefix)
	}
}

func TestGitAdapterExactRevisionFetchesAndDetaches(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://example.test/repo.git",
		"rev": "0123456789abcdef",
	}}
	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatal(err)
	}
	if len(fr.Calls) != 3 {
		t.Fatalf("calls=%d want 3: %+v", len(fr.Calls), fr.Calls)
	}
	clone := fr.Calls[0]
	if clone.Name != "git" || !containsArg(clone.Args, "--no-checkout") {
		t.Fatalf("clone must use --no-checkout: %+v", clone)
	}
	cloneDir := clone.Args[len(clone.Args)-1]
	fetchWant := []string{"-C", cloneDir, "fetch", "--depth", "1", "origin", "0123456789abcdef"}
	if got := fr.Calls[1]; got.Name != "git" || !reflect.DeepEqual(got.Args, fetchWant) {
		t.Fatalf("fetch=%+v want git %v", got, fetchWant)
	}
	checkoutWant := []string{"-C", cloneDir, "checkout", "--detach", "FETCH_HEAD"}
	if got := fr.Calls[2]; got.Name != "git" || !reflect.DeepEqual(got.Args, checkoutWant) {
		t.Fatalf("checkout=%+v want git %v", got, checkoutWant)
	}
}

func TestGitAdapterDepthZeroOmitsDepthFlag(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":   "https://example.test/repo.git",
		"depth": int64(0),
	}}
	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatal(err)
	}
	if containsArg(fr.Calls[0].Args, "--depth") {
		t.Fatalf("depth=0 must omit --depth: %v", fr.Calls[0].Args)
	}
}

func TestGitAdapterRejectsLatestWithExplicitRevision(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://example.test/{latest}/repo.git",
		"tag": "v1.2.3",
	}}
	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err == nil {
		t.Fatal("expected {latest} plus explicit tag to be rejected")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("conflicting revision intent reached runner: %+v", fr.Calls)
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestGitAdapterCheckVerifiesRequestedRevisionWhenRepoIsOwned(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{
		"extract_to": dir,
		"rev":        "deadbeef",
	}}

	fr := &run.FakeRunner{Stdout: "0123456789abcdef\n0123456789abcdef\n"}
	if !NewGitAdapter().Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should accept matching HEAD and requested revision")
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Name != "git" {
		t.Fatalf("unexpected calls: %+v", fr.Calls)
	}
	want := []string{"-C", dir, "rev-parse", "HEAD", "deadbeef"}
	if !reflect.DeepEqual(fr.Calls[0].Args, want) {
		t.Fatalf("argv=%v want=%v", fr.Calls[0].Args, want)
	}

	fr = &run.FakeRunner{Stdout: "0123456789abcdef\nffffffffffffffff\n"}
	if NewGitAdapter().Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should reject revision drift")
	}
}

func TestGitAdapterInstalledVersionReportsOwnedRepoHEAD(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":        "https://example.test/repo.git",
		"extract_to": dir,
		"branch":     "main",
	}}
	fr := &run.FakeRunner{Stdout: "0123456789abcdef\n"}
	got, err := NewGitAdapter().InstalledVersion(context.Background(), fr, nil, mc)
	if err != nil {
		t.Fatal(err)
	}
	if got != "0123456789abcdef" {
		t.Fatalf("InstalledVersion=%q want commit HEAD", got)
	}
}

func TestGitAdapterSubmodulesAreExplicitTypedStep(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":        "https://example.test/repo.git",
		"submodules": true,
	}}
	if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatal(err)
	}
	if len(fr.Calls) != 2 {
		t.Fatalf("calls=%d want clone + submodule: %+v", len(fr.Calls), fr.Calls)
	}
	cloneDir := fr.Calls[0].Args[len(fr.Calls[0].Args)-1]
	want := []string{"-C", cloneDir, "submodule", "update", "--init", "--recursive"}
	if got := fr.Calls[1]; got.Name != "git" || !reflect.DeepEqual(got.Args, want) {
		t.Fatalf("submodule call=%+v want git %v", got, want)
	}
}

func TestGitAdapterRejectsInvalidDepthBeforeClone(t *testing.T) {
	for _, depth := range []any{int64(-1), "-1", "shallow"} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			fr := &run.FakeRunner{}
			mc := &config.MethodCandidate{Config: map[string]any{
				"url":   "https://example.test/repo.git",
				"depth": depth,
			}}
			if err := NewGitAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc); err == nil {
				t.Fatalf("expected invalid depth %v to fail", depth)
			}
			if len(fr.Calls) != 0 {
				t.Fatalf("invalid depth reached runner: %+v", fr.Calls)
			}
		})
	}
}

func TestGitAdapterResolvePlanProjectsSourceAndRevision(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "git", Config: map[string]any{
		"url": "https://example.test/repo.git",
		"rev": "deadbeef",
	}}
	intent := plan.New("demo", "git", true)
	intent.Artifacts = []plan.Artifact{{LocalPath: "bin/demo"}}
	intent.Entrypoints = map[string]string{"demo": "/usr/local/bin/demo"}
	got, err := NewGitAdapter().ResolvePlan(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "demo"}, mc, &intent)
	if err != nil {
		t.Fatal(err)
	}
	if got.Identity.Source != "https://example.test/repo.git" || got.Identity.Revision != "deadbeef" {
		t.Fatalf("identity = %+v", got.Identity)
	}
	got.Artifacts[0].LocalPath = "mutated"
	got.Entrypoints["demo"] = "mutated"
	if intent.Artifacts[0].LocalPath == "mutated" || intent.Entrypoints["demo"] == "mutated" {
		t.Fatal("resolved plan aliases input intent")
	}
}

func TestGitAdapterResolvePlanPinsMutableRefs(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct {
		name   string
		field  string
		ref    string
		stdout string
	}{
		{"branch", "branch", "refs/heads/main", commit + "\trefs/heads/main\n"},
		{"tag", "tag", "refs/tags/v1", commit + "\trefs/tags/v1\n"},
		{"annotated tag", "tag", "refs/tags/v1", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\trefs/tags/v1\n" + commit + "\trefs/tags/v1^{}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mc := &config.MethodCandidate{Kind: "git", Config: map[string]any{"url": "https://example.test/repo.git", tc.field: strings.TrimPrefix(strings.TrimPrefix(tc.ref, "refs/heads/"), "refs/tags/")}}
			intent := plan.New("demo", "git", true)
			mode := plan.VersionGitBranch
			if tc.field == "tag" {
				mode = plan.VersionGitTag
			}
			intent.Identity.RequestedVersion = &plan.VersionIntent{Mode: mode, Value: mc.Config[tc.field].(string)}
			fr := &run.FakeRunner{Stdout: tc.stdout}
			resolved, err := NewGitAdapter().ResolvePlan(context.Background(), fr, &config.Tool{Name: "demo"}, mc, &intent)
			if err != nil {
				t.Fatal(err)
			}
			if resolved.Identity.Revision != commit {
				t.Fatalf("revision = %q, want %q", resolved.Identity.Revision, commit)
			}
			clone, err := resolvedCloneSourceFromPlan(resolved)
			if err != nil || clone.Revision != commit || clone.Branch != "" || clone.Tag != "" {
				t.Fatalf("clone source = %+v, error = %v; want pinned commit", clone, err)
			}
			if len(fr.Calls) != 1 || fr.Calls[0].Name != "git" || !reflect.DeepEqual(fr.Calls[0].Args, []string{"ls-remote", "https://example.test/repo.git", tc.ref, tc.ref + "^{}"}) {
				t.Fatalf("remote lookup = %+v", fr.Calls)
			}
		})
	}
}

func TestGitAdapterResolvePlanRejectsMissingRemoteRef(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "git", Config: map[string]any{"url": "https://example.test/repo.git", "branch": "main"}}
	intent := plan.New("demo", "git", true)
	_, err := NewGitAdapter().ResolvePlan(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "demo"}, mc, &intent)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("ResolvePlan() error = %v, want missing reference", err)
	}
}

func TestGitAdapterResolvePlanUsesLockedRevisionWithoutRemoteLookup(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	mc := &config.MethodCandidate{
		Kind:           "git",
		LockedRevision: commit,
		Config:         map[string]any{"url": "https://example.test/repo.git", "branch": "main"},
	}
	intent := plan.New("demo", "git", true)
	intent.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionGitBranch, Value: "main"}
	runner := &run.FakeRunner{}
	resolved, err := NewGitAdapter().ResolvePlan(context.Background(), runner, &config.Tool{Name: "demo"}, mc, &intent)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Identity.Revision != commit {
		t.Fatalf("revision = %q, want locked commit %q", resolved.Identity.Revision, commit)
	}
	if len(runner.Calls) != 0 {
		t.Fatalf("locked resolution made remote calls: %+v", runner.Calls)
	}
}
