package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

type lazyPinAdapter struct {
	phaseTestAdapter
	path     string
	installs int
}

func (a *lazyPinAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	resolved.Identity.Version = method.LockedVersion
	return &resolved, nil
}

func (a *lazyPinAdapter) InstallResolved(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	a.installs++
	persisted, err := lock.Load(a.path)
	if err != nil || persisted == nil {
		return fmt.Errorf("read pre-effect lock: %v", err)
	}
	pin := persisted.Tools[tool.Name+"/"+method.Kind+"/0"]
	if pin.PackageVersion != "1.2.3" || method.LockedVersion != pin.PackageVersion || resolved.Identity.Version != pin.PackageVersion || persisted.RecipeDigest[tool.Name] != tool.Recipe.Digest {
		return fmt.Errorf("pre-effect lock does not match candidate: %+v / %+v", pin, resolved.Identity)
	}
	a.observation = &plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: resolved.Identity.Package, Version: resolved.Identity.Version}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}
	return nil
}

func TestInstallLazyRegistryAlternatives(t *testing.T) {
	for _, tc := range []struct {
		name      string
		npm, pnpm bool
		want      string
	}{
		{"npm only", true, false, "npm"}, {"pnpm only", false, true, "pnpm"}, {"both missing", false, false, ""}, {"both available", true, true, "npm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "depengine.lock")
			tool := &config.Tool{Name: "bun-runtime", Recipe: &config.RecipeOrigin{Digest: "sha256:" + strings.Repeat("a", 64)}, Methods: []*config.MethodCandidate{
				{Kind: "npm", Config: map[string]any{"pkg": "bun"}}, {Kind: "pnpm", Config: map[string]any{"pkg": "bun"}},
			}}
			schema := &config.Schema{Defaults: config.Defaults{MethodOrder: []string{"npm", "pnpm"}}, Tools: map[string]*config.Tool{tool.Name: tool}}
			runner := &run.FakeRunner{Stdout: `"1.2.3"`}
			lk, err := resolveInstallLock(context.Background(), installPlan{lockPath: path}, schema, log.Default, runner)
			if err != nil {
				t.Fatal(err)
			}
			if err := lock.Save(path, lk); err != nil {
				t.Fatal(err)
			}
			npm := &lazyPinAdapter{phaseTestAdapter: phaseTestAdapter{kind: "npm", available: tc.npm, observation: &plan.Observation{Presence: plan.PresenceAbsent}}, path: path}
			pnpm := &lazyPinAdapter{phaseTestAdapter: phaseTestAdapter{kind: "pnpm", available: tc.pnpm, observation: &plan.Observation{Presence: plan.PresenceAbsent}}, path: path}
			ex := exec.New()
			exec.WithRunner(runner)(ex)
			exec.WithAdapters(npm, pnpm)(ex)
			exec.WithCandidatePinning(newLegacyCandidatePinner(lk, path, false, runner))(ex)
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
			queries := []string{}
			for _, call := range runner.Calls {
				if call.Name == "npm" || call.Name == "pnpm" {
					queries = append(queries, call.Name)
				}
			}
			if tc.want == "" {
				if len(queries) != 0 {
					t.Fatalf("unexpected queries: %v", queries)
				}
			} else if len(queries) != 1 || queries[0] != tc.want {
				t.Fatalf("queries = %v, want only %s", queries, tc.want)
			}
			persisted, err := lock.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(persisted.Tools) != len(queries) || persisted.RecipeDigest[tool.Name] != tool.Recipe.Digest {
				t.Fatalf("unexpected lock: %+v", persisted)
			}
		})
	}
}

func TestLazyCandidatePinPreservesOrdinalAndOutOfScopePins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "depengine.lock")
	first := &config.MethodCandidate{Kind: "npm", Label: "first", Config: map[string]any{"pkg": "first"}}
	second := &config.MethodCandidate{Kind: "npm", Label: "second", Config: map[string]any{"pkg": "second"}}
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{first, second}}
	schema := &config.Schema{Tools: map[string]*config.Tool{tool.Name: tool}}
	methods, sources, err := lock.SnapshotIntentMetadata(schema)
	if err != nil {
		t.Fatal(err)
	}
	lk := &lock.Lock{Version: 1, MethodsHash: methods, SourceHash: sources, Tools: map[string]lock.ToolPin{"outside/http/0": {Latest: "v9"}}, RecipeDigest: map[string]string{"outside": "sha256:" + strings.Repeat("b", 64)}}
	if err := lock.Save(path, lk); err != nil {
		t.Fatal(err)
	}
	runner := &run.FakeRunner{Stdout: `"1.2.3"`}
	pin := newLegacyCandidatePinner(lk, path, false, runner)
	for range 2 {
		selected, err := pin(context.Background(), tool, second, second)
		if err != nil || selected.LockedVersion != "1.2.3" {
			t.Fatalf("selected = %+v, %v", selected, err)
		}
	}
	persisted, err := lock.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.Calls) != 1 || len(persisted.Tools) != 2 || persisted.Tools["demo/npm/1"].PackageVersion != "1.2.3" || persisted.Tools["outside/http/0"].Latest != "v9" || persisted.RecipeDigest["outside"] != lk.RecipeDigest["outside"] || persisted.MethodsHash["demo"] != methods["demo"] {
		t.Fatalf("unexpected lock or queries: %+v, %+v", persisted, runner.Calls)
	}
	if first.LockedVersion != "" || second.LockedVersion != "" {
		t.Fatal("declared candidates mutated")
	}
}

func TestLazyCandidateDryRunAndWriteFailure(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprint(dryRun), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "missing", "depengine.lock")
			if !dryRun {
				path = t.TempDir() /* rename over a directory must fail */
			}
			method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "demo"}}
			tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{method}}
			lk := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{}}
			selected, err := newLegacyCandidatePinner(lk, path, dryRun, &run.FakeRunner{Stdout: `"1.2.3"`})(context.Background(), tool, method, method)
			if dryRun {
				if err != nil || selected.LockedVersion != "1.2.3" {
					t.Fatalf("dry-run pin = %+v, %v", selected, err)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("dry-run wrote lock: %v", err)
				}
			} else if err == nil || selected != nil || len(lk.Tools) != 0 {
				t.Fatalf("failed save published a pin: %+v, %v", selected, err)
			}
		})
	}
}
