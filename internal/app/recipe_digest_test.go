package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func writeCatalogRecipe(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, name+".toml")
	if !strings.HasPrefix(body, "recipe_version") {
		body = "recipe_version = 1\n" + body
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func catalogRecipeBody(url, checksum string) string {
	return "[packages.%s]\nmethod_only = [\"http\"]\n[packages.%s.http]\nurl = \"" + url + "\"\nchecksum = \"" + checksum + "\"\n"
}

// A changed catalog recipe requires a full refresh even if its method
// slot and package-source list have not changed.
func TestRunUpdateProfileRejectsRetainedRecipeDrift(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	catalogRoot := filepath.Join(dir, "catalog")
	if err := os.Mkdir(catalogRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	oldChecksum := "sha256:" + strings.Repeat("a", 64)
	newChecksum := "sha256:" + strings.Repeat("b", 64)
	profiledChecksum := "sha256:" + strings.Repeat("c", 64)

	writeCatalogRecipe(t, catalogRoot, "profiled", strings.ReplaceAll(catalogRecipeBody("https://example.com/profiled", profiledChecksum), "%s", "profiled"))
	writeCatalogRecipe(t, catalogRoot, "outside", strings.ReplaceAll(catalogRecipeBody("https://example.com/outside-v1", oldChecksum), "%s", "outside"))

	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.profiled]\ntags = [\"dev\"]\n\n[tools.outside]\ntags = [\"other\"]\n")

	catalog := config.NewCatalog([]string{catalogRoot})
	oldRecipe, err := catalog.Lookup("outside")
	if err != nil {
		t.Fatal(err)
	}
	profiledRecipe, err := catalog.Lookup("profiled")
	if err != nil {
		t.Fatal(err)
	}
	profile, manifest, lockFlag := "", "", ""
	noManifest, frozen, dryRun, verbose, quiet := true, false, false, false, false
	opts := updateOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, lock: &lockFlag, profile: &profile, frozen: &frozen, dryRun: &dryRun, verbose: &verbose, quiet: &quiet, json: new(bool), prune: new(bool), catalog: catalog}
	refresh := func() error { return runUpdate(context.Background(), opts) }
	if err := refresh(); err != nil {
		t.Fatalf("initial update: %v", err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	before, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil {
		t.Fatal(err)
	}
	writeCatalogRecipe(t, catalogRoot, "outside", strings.ReplaceAll(catalogRecipeBody("https://example.com/outside-v2", newChecksum), "%s", "outside"))
	profile = "dev"
	if err := refresh(); err == nil {
		t.Fatal("profile accepted stale recipe")
	}
	after, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("profile changed lock on recipe drift: %v", err)
	}
	profile = ""
	if err := refresh(); err != nil {
		t.Fatalf("full update after recipe change: %v", err)
	}

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Version != lock.CurrentVersion {
		t.Fatalf("lock = %#v, want v%d", got, lock.CurrentVersion)
	}
	newRecipe, err := catalog.Lookup("outside")
	if err != nil {
		t.Fatal(err)
	}
	if newRecipe.Digest == oldRecipe.Digest {
		t.Fatal("test fixture did not change the recipe digest")
	}
	if got.RecipeDigest["outside"] != newRecipe.Digest {
		t.Fatalf("outside recipe digest = %q, want refreshed %q", got.RecipeDigest["outside"], newRecipe.Digest)
	}
	if got.RecipeDigest["profiled"] != profiledRecipe.Digest {
		t.Fatalf("profiled recipe digest = %q, want unchanged %q", got.RecipeDigest["profiled"], profiledRecipe.Digest)
	}
	projection, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := projection.EntryForTool("outside")
	if !ok {
		t.Fatal("outside entry missing from refreshed projection")
	}
	if len(entry.Identity.Artifacts) != 1 || entry.Identity.Artifacts[0].URL != "https://example.com/outside-v2" {
		t.Fatalf("outside artifacts = %#v, want the new recipe URL", entry.Identity.Artifacts)
	}
}

// recipeDigestCountingAdapter counts every AdapterV2 operation, so a
// refusal before execution is observable as zero. All nine interface
// methods are overridden; none can reach the embedded phaseTestAdapter
// uncounted.
type recipeDigestCountingAdapter struct {
	phaseTestAdapter
	operations int
	installs   int
}

var _ exec.AdapterV2 = (*recipeDigestCountingAdapter)(nil)

func (a *recipeDigestCountingAdapter) Kind() string {
	a.operations++
	return a.phaseTestAdapter.Kind()
}

func (a *recipeDigestCountingAdapter) Available(ctx context.Context, runner run.Runner) bool {
	a.operations++
	return a.phaseTestAdapter.Available(ctx, runner)
}

func (a *recipeDigestCountingAdapter) ResolvePlan(ctx context.Context, runner run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	a.operations++
	return a.phaseTestAdapter.ResolvePlan(ctx, runner, tool, method, intent)
}

func (a *recipeDigestCountingAdapter) Observe(ctx context.Context, runner run.Runner, tool *config.Tool, method *config.MethodCandidate) (plan.Observation, error) {
	a.operations++
	return a.phaseTestAdapter.Observe(ctx, runner, tool, method)
}

func (a *recipeDigestCountingAdapter) InstallResolved(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	a.operations++
	a.installs++
	a.observation = &plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: resolved.Identity.Package, Version: resolved.Identity.Version},
		KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
	}
	return nil
}

func (a *recipeDigestCountingAdapter) Remove(ctx context.Context, runner run.Runner, tool *config.Tool, method *config.MethodCandidate) error {
	a.operations++
	return a.phaseTestAdapter.Remove(ctx, runner, tool, method)
}

func (a *recipeDigestCountingAdapter) CanRemove() bool {
	a.operations++
	return a.phaseTestAdapter.CanRemove()
}

func (a *recipeDigestCountingAdapter) CheckAvailable(ctx context.Context, runner run.Runner, tool *config.Tool, method *config.MethodCandidate) bool {
	a.operations++
	return a.phaseTestAdapter.CheckAvailable(ctx, runner, tool, method)
}

func (a *recipeDigestCountingAdapter) CheckHostCompatibility(tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan, facts *platform.Facts, clan string) error {
	a.operations++
	return a.phaseTestAdapter.CheckHostCompatibility(tool, method, intent, facts, clan)
}

// The A0 digest case closes at this layer, not in the npm executor: an npm
// tool supplied by a catalog recipe whose digest diverges from the v2 lock
// is refused while loading the lockfile, before any AdapterV2 operation.
// This test mirrors runInstall's ordering (applyInstallLock, then Execute
// only on success) with a counting adapter; the production ordering itself
// is pinned end to end by
// TestInstallCLIRejectsDivergentNPMRecipeDigestBeforeInvokingNPM below. The
// matching-digest control executes and installs, proving the fixture is
// otherwise installable, so neutralizing the ValidateRecipeDigests call in
// loadLockfile makes the divergent case behave like the control and fails
// this test.
func TestInstallLockRejectsDivergentNPMRecipeDigestBeforeAnyAdapterOperation(t *testing.T) {
	current := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name    string
		stored  string
		wantErr bool
	}{
		{"matching digest", current, false},
		{"divergent digest", "sha256:" + strings.Repeat("b", 64), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			dir := t.TempDir()
			schemaPath := filepath.Join(dir, "schema.toml")
			lockPath := filepath.Join(dir, "depengine.lock")
			lk, err := lock.NewUniversal(plan.LockDocument{
				Version: plan.CurrentLockVersion,
				Entries: []plan.LockProjection{{
					Version:   plan.CurrentLockVersion,
					Tool:      plan.ToolIdentity{Name: "probe"},
					Candidate: plan.CandidateIdentity{Method: "npm", Explicit: true},
					Stability: plan.LockImmutable,
					Identity:  plan.LockIdentity{Package: "@scope/cli", Version: "1.2.3", Registry: "https://registry.example.test/"},
				}},
			}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := lk.SetRecipeDigests(map[string]string{"probe": tc.stored}); err != nil {
				t.Fatal(err)
			}
			if err := lock.Save(lockPath, lk); err != nil {
				t.Fatal(err)
			}
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"probe": {
					Name:   "probe",
					Recipe: &config.RecipeOrigin{Name: "probe", Digest: current},
					Methods: []*config.MethodCandidate{
						{Kind: "npm", Config: map[string]any{"pkg": "@scope/cli", "registry": "https://registry.example.test/"}},
					},
				},
			}}
			adapter := &recipeDigestCountingAdapter{phaseTestAdapter: phaseTestAdapter{
				kind:        "npm",
				available:   true,
				observation: &plan.Observation{Presence: plan.PresenceAbsent},
			}}
			ex := exec.New()
			exec.WithRunner(&run.FakeRunner{})(ex)
			exec.WithAdapters(adapter)(ex)
			// Registration consults Kind(); start counting after setup so
			// zero means no operation during lock resolution or execution.
			adapter.operations = 0
			p := installPlan{schema: schemaPath, lockPath: lockPath}
			// Mirror runInstall's ordering: a lock refusal returns before
			// the executor runs, so no adapter operation may happen.
			ctx, got, err := applyInstallLock(context.Background(), &p, schema, ex, log.Default)
			if tc.wantErr {
				if err == nil {
					t.Fatal("divergent recipe digest accepted; want refusal before execution")
				}
				if got != nil {
					t.Fatalf("lock = %+v, want nil on refusal", got)
				}
				if adapter.operations != 0 || adapter.installs != 0 {
					t.Fatalf("adapter operations = %d (installs %d), want 0 on refusal", adapter.operations, adapter.installs)
				}
				return
			}
			if err != nil || got == nil {
				t.Fatalf("matching recipe digest = (%+v, %v), want accepted lock", got, err)
			}
			report, err := ex.Execute(ctx, schema, "")
			if err != nil {
				t.Fatalf("execute matching digest: %v", err)
			}
			if report.Success != 1 || adapter.installs != 1 {
				t.Fatalf("report = %+v, installs = %d; want one installed tool", report, adapter.installs)
			}
			if adapter.operations == 0 {
				t.Fatal("matching control performed no adapter operations; fixture does not reach execution")
			}
		})
	}
}

// End to end through the real install command: a divergent catalog recipe
// digest is refused before the executor runs, so the npm subprocess is
// never invoked. The matching control reaches `npm install`, proving the
// fixture is installable through the production path. Moving the digest
// gate after Executor.Execute would let Observe invoke `npm ls` first and
// fail the zero-calls assertion; neutralizing ValidateRecipeDigests would
// make the divergent case install like the control.
func TestInstallCLIRejectsDivergentNPMRecipeDigestBeforeInvokingNPM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell command doubles")
	}
	for _, tc := range []struct {
		name      string
		divergent bool
	}{
		{"matching digest", false},
		{"divergent digest", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			for _, name := range []string{"STATE", "CONFIG", "CACHE", "DATA"} {
				t.Setenv("XDG_"+name+"_HOME", filepath.Join(dir, strings.ToLower(name)))
			}
			bin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(bin, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/usr/bin/printf", filepath.Join(bin, "printf")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			t.Setenv("FIXTURE_ROOT", dir)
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
    : > "$FIXTURE_ROOT/installed" ;;
  *) exit 95 ;;
esac
`)
			detector := filepath.Join(dir, "detect.sh")
			writeExecutableFixture(t, detector, `#!/bin/sh
printf '%s\n' '{"target_arch":"x86_64","distro_id":"arch","distro_name":"Arch Linux","distro_version":"2026.09","target_family":"unix","detection_method":"os-release","confidence":"high"}'
`)
			t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)

			catalogRoot := filepath.Join(dir, "catalog")
			if err := os.Mkdir(catalogRoot, 0o700); err != nil {
				t.Fatal(err)
			}
			writeCatalogRecipe(t, catalogRoot, "probe", "[packages.probe]\nmethod_only = [\"npm\"]\n[packages.probe.npm]\npkg = \"probe\"\nversion = \"1.2.3\"\n")
			recipe, err := config.NewCatalog([]string{catalogRoot}).Lookup("probe")
			if err != nil {
				t.Fatal(err)
			}
			stored := recipe.Digest
			if tc.divergent {
				stored = "sha256:" + strings.Repeat("b", 64)
			}
			schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.probe]\ntags = [\"dev\"]\n")
			lk, err := lock.NewUniversal(plan.LockDocument{
				Version: plan.CurrentLockVersion,
				Entries: []plan.LockProjection{{
					Version:         plan.CurrentLockVersion,
					Tool:            plan.ToolIdentity{Name: "probe"},
					Candidate:       plan.CandidateIdentity{Method: "npm", Explicit: true},
					RequestedMode:   plan.VersionExact,
					RequestedIntent: &plan.VersionIntent{Mode: plan.VersionExact, Value: "1.2.3"},
					Stability:       plan.LockImmutable,
					Identity:        plan.LockIdentity{Package: "probe", Version: "1.2.3"},
				}},
			}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := lk.SetRecipeDigests(map[string]string{"probe": stored}); err != nil {
				t.Fatal(err)
			}
			if err := lock.Save(filepath.Join(dir, "depengine.lock"), lk); err != nil {
				t.Fatal(err)
			}

			cmd := newInstallCmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			cmd.SetArgs([]string{"--schema", schemaPath, "--no-manifest", "--catalog", catalogRoot})
			err = cmd.ExecuteContext(context.Background())
			// #nosec G304 -- fixture-owned file inside the test temp dir.
			calls, readErr := os.ReadFile(filepath.Join(dir, "npm-calls"))
			if tc.divergent {
				if err == nil {
					t.Fatal("divergent recipe digest accepted by install command")
				}
				if readErr == nil && len(calls) != 0 {
					t.Fatalf("npm invoked before digest refusal:\n%s", calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("matching digest install: %v", err)
			}
			if readErr != nil {
				t.Fatalf("matching control never invoked npm: %v", readErr)
			}
			if !strings.Contains(string(calls), "install -g probe@1.2.3") {
				t.Fatalf("matching control did not reach npm install:\n%s", calls)
			}
		})
	}
}
