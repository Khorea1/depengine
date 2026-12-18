package ecosystem

import (
	"crypto/sha256"
	"errors"
	"fmt"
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

func testLuaNPM(t *testing.T, override string) exec.AdapterV2 {
	t.Helper()
	source, err := os.ReadFile("../../adapters/npm.lua")
	if err != nil {
		t.Fatal(err)
	}
	if override != "" {
		source = append([]byte("local input = ...\n"+override+"\n"), source...)
	}
	path := filepath.Join(t.TempDir(), "npm.lua")
	if err := os.WriteFile(path, source, 0600); err != nil { // #nosec G703 -- private test directory
		t.Fatal(err)
	}
	adapter, err := LoadLuaNPM(path, fmt.Sprintf("sha256:%x", sha256.Sum256(source)))
	if err != nil {
		t.Fatal(err)
	}
	// The adapter must never reopen a mutable path between phases.
	if err := os.WriteFile(path, []byte("return {}"), 0600); err != nil {
		t.Fatal(err)
	}
	return adapter
}

func TestLuaNPMPlanAndExecutionParity(t *testing.T) {
	external := testLuaNPM(t, "")
	for _, tc := range []struct{ name, pkg, requested, locked, registry, spec, inventory string }{
		{"implicit package", "", "", "", "", "demo", "demo"},
		{"exact", "pkg", "1.2.3", "", "", "pkg@1.2.3", "pkg"},
		{"binary name", "npm", "11.0.0", "", "", "npm@11.0.0", "npm"},
		{"subcommand name", "install", "1.0.0", "", "", "install@1.0.0", "install"},
		{"scoped pin", "@org/tool", "", "2.1.0", "https://registry.example.org", "@org/tool@2.1.0", "@org/tool"},
		{"alias", "demo@npm:@org/tool", "3.0.0", "", "", "demo@npm:@org/tool@3.0.0", "demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var baseline *plan.ResolvedInstallPlan
			for _, adapter := range []exec.AdapterV2{NewBaseAdapter(Configs["npm"]), external} {
				m := &config.MethodCandidate{Kind: "npm", Config: map[string]any{}, LockedVersion: tc.locked}
				for k, v := range map[string]string{"pkg": tc.pkg, "version": tc.requested, "registry": tc.registry} {
					if v != "" {
						m.Config[k] = v
					}
				}
				tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{m}}
				rn := &run.FakeRunner{}
				ex := exec.New()
				exec.WithAdapters(adapter)(ex)
				exec.WithRunner(rn)(ex)
				resolved, err := ex.ResolveCandidatePlan(t.Context(), tool, m, "")
				if err != nil {
					t.Fatal(err)
				}
				if baseline == nil {
					baseline = resolved
				} else if !reflect.DeepEqual(baseline, resolved) {
					t.Fatalf("resolved plans differ: Go=%+v Lua=%+v", baseline, resolved)
				}
				// A stale candidate cannot redirect an already resolved install.
				stale := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "wrong", "version": "9", "registry": "https://wrong.example.org"}}
				rn.Calls = nil
				if err := adapter.InstallResolved(t.Context(), rn, tool, stale, resolved); err != nil {
					t.Fatal(err)
				}
				if err := adapter.Remove(t.Context(), rn, tool, m); err != nil {
					t.Fatal(err)
				}
				install := []string{"install", "-g", tc.spec}
				if tc.registry != "" {
					install = append(install, "--registry", tc.registry)
				}
				install = append(install, "--allow-scripts="+tc.inventory)
				want := []run.FakeCall{
					{Name: "which", Args: []string{"npm"}},
					{Name: "npm", Args: install},
					{Name: "npm", Args: []string{"uninstall", "-g", tc.inventory}},
				}
				if !reflect.DeepEqual(rn.Calls, want) {
					t.Fatalf("%T: got %+v want %+v", adapter, rn.Calls, want)
				}
			}
		})
	}
}

func TestLuaNPMRejectsUnauthorizedProposals(t *testing.T) {
	tool := &config.Tool{Name: "demo"}
	m := &config.MethodCandidate{Kind: "npm", Config: map[string]any{}, LockedVersion: "1.2.3"}
	p := plan.New("demo", "npm", true)
	p.Identity.Package = "demo"
	p.Identity.Version = m.LockedVersion
	p.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	for _, tc := range []struct{ phase, reply string }{
		{"resolve", `{version="latest"}`},
		{"probe", `{argv={"npm","install","-g","other","--force"}}`},
		{"probe", `{argv={"npm","ls","-g","--depth=0","--json"}, env={}}`},
		{"observe", `{presence="absent"}`},
		{"install", `{argv={"npm","install","-g","demo@1.2.3","--allow-scripts=*"}}`},
		{"install", `{argv={"npm","install","-g","other@1.2.3","--allow-scripts=demo"}}`},
		{"remove", `{argv={"npm","uninstall","-g","other"}}`},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			a := testLuaNPM(t, fmt.Sprintf("if input.phase == %q then return %s end", tc.phase, tc.reply))
			rn := &run.FakeRunner{Stdout: `{"dependencies":{"demo":{"version":"1.2.3"}}}`}
			var err error
			switch tc.phase {
			case "resolve":
				_, err = a.ResolvePlan(t.Context(), rn, tool, m, &p)
			case "install":
				err = a.InstallResolved(t.Context(), rn, tool, m, &p)
			case "remove":
				err = a.Remove(t.Context(), rn, tool, m)
			default:
				_, err = a.Observe(t.Context(), rn, tool, m)
			}
			if err == nil || !strings.Contains(err.Error(), "Lua") {
				t.Fatalf("unexpected result %v", err)
			}
			for _, call := range rn.Calls {
				allowedProbe := tc.phase == "observe" && call.Name == "npm" && call.Args[0] == "ls"
				if call.Name != "which" && !allowedProbe {
					t.Fatalf("unauthorized call: %+v", call)
				}
			}
		})
	}
}

func TestLuaNPMFailuresMatchGo(t *testing.T) {
	m := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"version": "1.0.0"}, LockedVersion: "1.2.3"}
	tool := &config.Tool{Name: "demo"}
	p := plan.New("demo", "npm", true)
	p.Identity.Package = "demo"
	for _, a := range []exec.AdapterV2{NewBaseAdapter(Configs["npm"]), testLuaNPM(t, "")} {
		rn := &run.FakeRunner{LookPaths: map[string]bool{"npm": true}, ExitCode: 1}
		if _, err := a.ResolvePlan(t.Context(), rn, tool, m, &p); err == nil {
			t.Fatal("conflicting pin accepted")
		}
		if err := a.InstallResolved(t.Context(), rn, tool, m, &p); err == nil || len(rn.Calls) > 0 {
			t.Fatal("invalid operation reached runner")
		}
		p.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
		err := a.InstallResolved(t.Context(), rn, tool, m, &p)
		if err == nil || errors.Is(err, exec.ErrInstallNotStarted) || len(rn.Calls) != 2 {
			t.Fatalf("failed mutation: %v, %+v", err, rn.Calls)
		}
		p.Operations = nil
	}
}
