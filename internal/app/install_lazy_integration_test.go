package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

type policyInstallAdapter struct {
	phaseTestAdapter
	path     string
	installs int
}

func (a *policyInstallAdapter) InstallResolved(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	a.installs++
	if _, err := os.Stat(a.path); !os.IsNotExist(err) {
		return fmt.Errorf("unexpected project lock: %w", err)
	}
	if method.LockedVersion != "" {
		return fmt.Errorf("unexpected legacy pin: %s", method.LockedVersion)
	}
	a.observation = &plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: resolved.Identity.Package, Version: "1.2.3"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}
	return nil
}

func TestInstallPolicyRegistryAlternatives(t *testing.T) {
	for _, tc := range []struct {
		name      string
		npm, pnpm bool
		want      string
	}{
		{"npm only", true, false, "npm"}, {"pnpm only", false, true, "pnpm"}, {"both missing", false, false, ""}, {"both available", true, true, "npm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			path := filepath.Join(t.TempDir(), "depengine.lock")
			tool := &config.Tool{Name: "bun-runtime", Recipe: &config.RecipeOrigin{Digest: "sha256:" + strings.Repeat("a", 64)}, Methods: []*config.MethodCandidate{{Kind: "npm", Config: map[string]any{"pkg": "bun"}}, {Kind: "pnpm", Config: map[string]any{"pkg": "bun"}}}}
			schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"npm", "pnpm"}}, Tools: map[string]*config.Tool{tool.Name: tool}}
			if lk, err := resolveInstallLock(installPlan{lockPath: path}, schema, log.Default); err != nil || lk != nil {
				t.Fatalf("lock = %+v, %v", lk, err)
			}
			runner := &run.FakeRunner{}
			npm := &policyInstallAdapter{phaseTestAdapter: phaseTestAdapter{kind: "npm", available: tc.npm, observation: &plan.Observation{Presence: plan.PresenceAbsent}}, path: path}
			pnpm := &policyInstallAdapter{phaseTestAdapter: phaseTestAdapter{kind: "pnpm", available: tc.pnpm, observation: &plan.Observation{Presence: plan.PresenceAbsent}}, path: path}
			ex := exec.New()
			exec.WithRunner(runner)(ex)
			exec.WithAdapters(npm, pnpm)(ex)
			exec.WithNoImplicitReplacement()(ex)
			report, err := ex.Execute(context.Background(), schema, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Tools) != 1 {
				t.Fatalf("unexpected report: %+v", report.Tools)
			}
			if tc.want == "" {
				if report.Tools[0].Status != exec.StatusSkippedUnavailable || npm.installs+pnpm.installs != 0 {
					t.Fatalf("unexpected report: %+v", report.Tools)
				}
			} else if report.Tools[0].Status != exec.StatusInstalled || report.Tools[0].MethodKind != tc.want || npm.installs+pnpm.installs != 1 {
				t.Fatalf("unexpected report: %+v", report.Tools)
			}
			for _, call := range runner.Calls {
				if call.Name == "npm" || call.Name == "pnpm" {
					t.Fatalf("legacy query: %+v", call)
				}
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("project lock created: %v", err)
			}
		})
	}
}

// Exercise the actual CLI and ecosystem adapters against isolated command
// doubles. The fake manager refuses entry unless the local recovery fence is
// already durable and the project lock has not been created.
func TestPolicyInstallCLIRecoveryAndIdempotency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell command doubles")
	}
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			for _, name := range []string{"STATE", "CONFIG", "CACHE", "DATA"} {
				t.Setenv("XDG_"+name+"_HOME", filepath.Join(dir, strings.ToLower(name)))
			}
			bin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/usr/bin/printf", filepath.Join(bin, "printf")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			t.Setenv("FIXTURE_ROOT", dir)
			t.Setenv("FIXTURE_FAIL", fmt.Sprint(fail))
			writeExecutableFixture(t, filepath.Join(bin, "npm"), `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_ROOT/npm-calls"
case "$1" in
  ls)
    if test -f "$FIXTURE_ROOT/installed"; then
      printf '%s\n' '{"name":"global","dependencies":{"probe":{"version":"1.2.3"}}}'
    else
      printf '%s\n' '{"name":"global","dependencies":{}}'
    fi ;;
  install)
    test "$*" = 'install -g probe --allow-scripts=probe' || exit 90
    test ! -e "$FIXTURE_ROOT/depengine.lock" || exit 91
    /usr/bin/grep -q '"install_attempts"' "$XDG_STATE_HOME/depengine/state.json" || exit 92
    /usr/bin/grep -q '"probe"' "$XDG_STATE_HOME/depengine/state.json" || exit 93
    printf '%s\n' 'entered' >> "$FIXTURE_ROOT/mutations"
    : > "$FIXTURE_ROOT/installed"
    test "$FIXTURE_FAIL" = false || exit 94 ;;
  *) exit 95 ;;
esac
`)
			writeExecutableFixture(t, filepath.Join(bin, "pnpm"), `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_ROOT/pnpm-calls"
exit 96
`)
			detector := filepath.Join(dir, "detect.sh")
			writeExecutableFixture(t, detector, `#!/bin/sh
printf '%s\n' '{"target_arch":"x86_64","distro_id":"arch","distro_name":"Arch Linux","distro_version":"2026.09","target_family":"unix","detection_method":"os-release","confidence":"high"}'
`)
			t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)
			schema := writeUpdateTestSchema(t, dir, `schema_version = 1
[defaults]
method_order = ["npm", "pnpm"]
[tools.probe]
method_only = ["npm", "pnpm"]
[tools.probe.npm]
pkg = "probe"
[tools.probe.pnpm]
pkg = "probe"
`)
			runInstall := func() error {
				cmd := newInstallCmd()
				cmd.SilenceErrors, cmd.SilenceUsage = true, true
				cmd.SetArgs([]string{"--schema", schema, "--no-manifest", "--no-catalog"})
				return cmd.ExecuteContext(context.Background())
			}
			if err := runInstall(); (err != nil) != fail {
				t.Fatalf("first install error = %v, fail=%v", err, fail)
			}
			if _, err := os.Stat(filepath.Join(dir, "depengine.lock")); !os.IsNotExist(err) {
				t.Fatalf("project lock exists: %v", err)
			}
			stored, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			if _, pending := stored.InstallAttempts["probe"]; pending != fail {
				t.Fatalf("recovery marker = %v, fail=%v", pending, fail)
			}
			if err := runInstall(); (err != nil) != fail {
				t.Fatalf("second install error = %v, fail=%v", err, fail)
			}
			if !fail {
				// Change desired version; no implicit upgrade or fallback without a lock.
				// #nosec G304 -- fixture-controlled schema path inside the test temp dir.
				body, err := os.ReadFile(schema)
				if err != nil {
					t.Fatal(err)
				}
				changed := strings.Replace(string(body), "[tools.probe.npm]\npkg = \"probe\"", "[tools.probe.npm]\npkg = \"probe\"\nversion = \"2.0.0\"", 1)
				if err := os.WriteFile(schema, []byte(changed), 0600); err != nil { // #nosec G703 -- fixture-controlled schema path inside the test temp dir.
					t.Fatal(err)
				}
				if err := runInstall(); err == nil {
					t.Fatal("unlocked drift accepted")
				}
			}
			// #nosec G304 -- fixture-owned file inside the test temp dir.
			mutations, err := os.ReadFile(filepath.Join(dir, "mutations"))
			if err != nil || string(mutations) != "entered\n" {
				t.Fatalf("mutations=%q, err=%v", mutations, err)
			}
			// #nosec G304 -- fixture-owned file inside the test temp dir.
			calls, err := os.ReadFile(filepath.Join(dir, "npm-calls"))
			if err != nil || strings.Contains(string(calls), "view ") {
				t.Fatalf("unexpected resolution: %s, %v", calls, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "pnpm-calls")); !os.IsNotExist(err) {
				t.Fatalf("unreached pnpm invoked: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "depengine.lock")); !os.IsNotExist(err) {
				t.Fatalf("project lock exists: %v", err)
			}
		})
	}
}
