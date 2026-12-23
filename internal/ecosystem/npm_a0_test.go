// A0 slices 1-2 compare npm adapters offline through the same executor
// contract. Slice 2 adds differential validated absence and removal. Removal
// here is executor-level only (RemoveResolvedCandidate on a verified plan):
// app-level removal authorization, ownership, and preexistence phases are not
// promoted. The remaining preregistered cases are not promoted by this test:
// scripts, authorization, preexistence, pre-mutation failure, uncertain
// effects, replay, and digest.

package ecosystem_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

const npmA0Schema = `schema_version = 1

[tools.probe]
method_only = ["npm"]

[tools.probe.npm]
pkg = "@scope/cli"
registry = "https://registry.example.test/"
`

type npmA0Target struct {
	pkg, version, registry string
}

type npmA0Operation struct {
	kind, spec string
	target     npmA0Target
}

type npmA0Package struct {
	Version string `json:"version"`
}

type npmA0Inventory struct {
	packages   map[string]npmA0Package
	incomplete bool
}

type npmA0Result struct {
	target     npmA0Target
	operations []npmA0Operation
	inventory  map[string]npmA0Package
	status     exec.StatusEnum
	committed  bool
	ownership  string
}

func TestNPMA0Differential(t *testing.T) {
	envelope, err := lock.NewUniversal(plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{{
		Version:   plan.CurrentLockVersion,
		Tool:      plan.ToolIdentity{Name: "probe"},
		Candidate: plan.CandidateIdentity{Method: "npm", Explicit: true},
		Stability: plan.LockImmutable,
		Identity:  plan.LockIdentity{Package: "@scope/cli", Version: "1.2.3", Registry: "https://registry.example.test/"},
	}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	document, err := envelope.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}

	wantTarget := npmA0Target{pkg: "@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"}
	for _, tc := range []struct {
		name  string
		input npmA0Inventory
		want  npmA0Result
	}{
		{
			name:  "install pinned scoped package from empty inventory",
			input: npmA0Inventory{packages: map[string]npmA0Package{}},
			want: npmA0Result{
				target: wantTarget,
				operations: []npmA0Operation{
					{kind: "inventory"},
					{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget},
					{kind: "inventory"},
					{kind: "inventory"},
				},
				inventory: map[string]npmA0Package{"@scope/cli": {Version: "1.2.3"}},
				status:    exec.StatusInstalled,
				committed: true,
				ownership: "managed",
			},
		},
		{
			// Same non-empty inventory as the incomplete case below, but
			// complete: absence is validated, not unknown, so the pinned
			// package installs and the unrelated package is preserved.
			name:  "validated absence in complete inventory installs",
			input: npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}},
			want: npmA0Result{
				target: wantTarget,
				operations: []npmA0Operation{
					{kind: "inventory"},
					{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget},
					{kind: "inventory"},
					{kind: "inventory"},
				},
				inventory: map[string]npmA0Package{
					"unrelated":  {Version: "9.0.0"},
					"@scope/cli": {Version: "1.2.3"},
				},
				status:    exec.StatusInstalled,
				committed: true,
				ownership: "managed",
			},
		},
		{
			name:  "already present without adoption",
			input: npmA0Inventory{packages: map[string]npmA0Package{"@scope/cli": {Version: "1.2.3"}}},
			want: npmA0Result{
				target:     wantTarget,
				operations: []npmA0Operation{{kind: "inventory"}, {kind: "inventory"}},
				inventory:  map[string]npmA0Package{"@scope/cli": {Version: "1.2.3"}},
				status:     exec.StatusAlready,
				ownership:  "observed-only",
			},
		},
		{
			name:  "incomplete inventory fails closed",
			input: npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}, incomplete: true},
			want: npmA0Result{
				target:     wantTarget,
				operations: []npmA0Operation{{kind: "inventory"}},
				inventory:  map[string]npmA0Package{"unrelated": {Version: "9.0.0"}},
				status:     exec.StatusFailed,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var real, modeled npmA0Result
			t.Run("base", func(t *testing.T) {
				inventory := npmA0Inventory{packages: maps.Clone(tc.input.packages), incomplete: tc.input.incomplete}
				runner := &npmA0Runner{t: t, inventory: &inventory}
				real = runNPMA0(t, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, inventory.incomplete)
				real.operations, real.inventory = runner.operations, inventory.packages
				assertNPMA0Result(t, real, tc.want)
			})
			t.Run("bridge", func(t *testing.T) {
				bridge := &npmA0Bridge{inventory: npmA0Inventory{packages: maps.Clone(tc.input.packages), incomplete: tc.input.incomplete}}
				modeled = runNPMA0(t, document, bridge, &npmA0Runner{t: t}, bridge.inventory.incomplete)
				modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
				assertNPMA0Result(t, modeled, tc.want)
			})
			if !reflect.DeepEqual(modeled, real) {
				t.Errorf("npm differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
			}
		})
	}
}

type npmA0RemovalResult struct {
	operations  []npmA0Operation
	inventory   map[string]npmA0Package
	observation plan.Observation
}

// Removal differential: given the same verified resolved plan, both paths
// remove exactly the scoped package, preserve the unrelated package, and a
// fresh observation of the complete inventory validates absence afterwards
// (absence is observed, not assumed from the removal exit status).
func TestNPMA0DifferentialRemoval(t *testing.T) {
	want := npmA0RemovalResult{
		operations: []npmA0Operation{
			{kind: "remove", spec: "@scope/cli", target: npmA0Target{pkg: "@scope/cli"}},
			{kind: "inventory"},
		},
		inventory: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}},
		observation: plan.Observation{
			Presence:    plan.PresenceAbsent,
			Identity:    plan.ObservedIdentity{Package: "@scope/cli"},
			KnownFields: []plan.IdentityField{plan.FieldPackage},
		},
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{
			"unrelated":  {Version: "9.0.0"},
			"@scope/cli": {Version: "1.2.3"},
		}}
	}
	runRemoval := func(t *testing.T, adapter exec.AdapterV2, runner run.Runner) plan.Observation {
		t.Helper()
		if !adapter.CanRemove() {
			t.Fatal("npm adapter must report removal support")
		}
		ex := exec.New()
		exec.WithAdapters(adapter)(ex)
		tool := &config.Tool{Name: "probe"}
		method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{
			"pkg": "@scope/cli", "registry": "https://registry.example.test/",
		}}
		resolved := plan.New("probe", "npm", true)
		resolved.Identity.Package = "@scope/cli"
		resolved.Identity.Version = "1.2.3"
		resolved.Identity.Registry = "https://registry.example.test/"
		if err := ex.RemoveResolvedCandidate(t.Context(), runner, tool, method, &resolved); err != nil {
			t.Fatalf("RemoveResolvedCandidate: %v", err)
		}
		observation, err := adapter.Observe(t.Context(), runner, tool, method)
		if err != nil {
			t.Fatalf("Observe after removal: %v", err)
		}
		return observation
	}

	var real, modeled npmA0RemovalResult
	t.Run("base", func(t *testing.T) {
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		real.observation = runRemoval(t, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner)
		real.operations, real.inventory = runner.operations, inventory.packages
		if !reflect.DeepEqual(real, want) {
			t.Fatalf("npm removal outcome:\n got %+v\nwant %+v", real, want)
		}
	})
	t.Run("bridge", func(t *testing.T) {
		bridge := &npmA0Bridge{inventory: initial()}
		modeled.observation = runRemoval(t, bridge, &npmA0Runner{t: t})
		modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
		if !reflect.DeepEqual(modeled, want) {
			t.Fatalf("npm removal outcome:\n got %+v\nwant %+v", modeled, want)
		}
	})
	if !reflect.DeepEqual(modeled, real) {
		t.Errorf("npm removal differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
	}
}

func assertNPMA0Result(t *testing.T, got, want npmA0Result) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("npm outcome:\n got %+v\nwant %+v", got, want)
	}
}

func runNPMA0(t *testing.T, document plan.LockDocument, adapter exec.AdapterV2, runner run.Runner, incomplete bool) npmA0Result {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))

	schemaPath := filepath.Join(dir, "schema.toml")
	schema, err := config.ParseProjectSchemaBytes(schemaPath, []byte(npmA0Schema), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{}}); err != nil {
		t.Fatal(err)
	}
	before, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}

	ex := exec.New()
	exec.WithAdapters(adapter)(ex)
	exec.WithRunner(runner)(ex)
	exec.WithLockDocument(document)(ex)
	exec.WithOutput(io.Discard)(ex)
	exec.WithSchemaInfo(schemaPath, time.Time{})(ex)
	report, err := ex.Execute(t.Context(), schema, "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("expected one tool result, got %+v", report.Tools)
	}
	result := report.Tools[0]
	if result.Tool != "probe" || result.MethodKind != "npm" || result.PlanIntent == nil {
		t.Fatalf("expected resolved npm result: %+v", result)
	}
	after, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if incomplete {
		if !strings.Contains(result.Error, "desired state broken") {
			t.Fatalf("incomplete inventory did not break verification: %+v", result)
		}
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("incomplete inventory changed durable state:\n got %+v\nwant %+v", after, before)
		}
	} else if result.Error != "" {
		t.Fatalf("unexpected npm failure: %s", result.Error)
	}
	if len(after.OwnedResources)+len(after.InstallAttempts)+len(after.PreparationPlans)+len(after.ReplacementTransactions) != 0 {
		t.Fatalf("unexpected resource ownership or pending mutation: %+v", after)
	}

	identity := result.PlanIntent.Identity
	target := npmA0Target{pkg: identity.Package, version: identity.Version, registry: identity.Registry}
	got := npmA0Result{target: target, status: result.Status, committed: result.InstallCommitted}
	if len(after.Tools) != 0 {
		tracked, ok := after.Tools["probe"]
		wantConfig := map[string]any{"pkg": target.pkg, "version": target.version, "registry": target.registry}
		if len(after.Tools) != 1 || !ok || tracked.MethodKind != "npm" || tracked.Version != target.version || !reflect.DeepEqual(tracked.Config, wantConfig) {
			t.Fatalf("unexpected tracked npm state: %+v", after.Tools)
		}
		switch {
		case tracked.ObservedOnly && tracked.OwnerSchemaPath == "":
			got.ownership = "observed-only"
		case !tracked.ObservedOnly && tracked.OwnerSchemaPath == state.CanonicalSchemaPath(schemaPath):
			got.ownership = "managed"
		default:
			t.Fatalf("unexpected npm provenance: %+v", tracked)
		}
	}
	return got
}

type npmA0Runner struct {
	t          *testing.T
	inventory  *npmA0Inventory
	operations []npmA0Operation
}

func (r *npmA0Runner) LookPath(_ context.Context, name string) bool {
	return r.inventory != nil && name == "npm"
}

func (r *npmA0Runner) Run(_ context.Context, name string, args ...string) run.Result {
	if r.inventory != nil && name == "npm" {
		switch {
		case slices.Equal(args, []string{"ls", "-g", "--depth=0", "--json"}):
			r.operations = append(r.operations, npmA0Operation{kind: "inventory"})
			stdout, err := json.Marshal(struct {
				Dependencies map[string]npmA0Package `json:"dependencies"`
			}{Dependencies: r.inventory.packages})
			if err != nil {
				r.t.Errorf("encode fake npm inventory: %v", err)
				return run.Result{Err: err}
			}
			if r.inventory.incomplete {
				return run.Result{Stdout: stdout, WaitErr: errors.New("incomplete inventory capture")}
			}
			return run.Result{Stdout: stdout}
		case len(args) == 6 && args[0] == "install" && args[1] == "-g" && args[3] == "--registry":
			if at := strings.LastIndexByte(args[2], '@'); at > 0 && at < len(args[2])-1 && args[5] == "--allow-scripts="+args[2][:at] {
				target := npmA0Target{pkg: args[2][:at], version: args[2][at+1:], registry: args[4]}
				r.operations = append(r.operations, npmA0Operation{kind: "install", spec: args[2], target: target})
				r.inventory.packages[target.pkg] = npmA0Package{Version: target.version}
				return run.Result{}
			}
		case len(args) == 3 && args[0] == "uninstall" && args[1] == "-g":
			if _, ok := r.inventory.packages[args[2]]; ok {
				r.operations = append(r.operations, npmA0Operation{
					kind: "remove", spec: args[2], target: npmA0Target{pkg: args[2]},
				})
				delete(r.inventory.packages, args[2])
				return run.Result{}
			}
		}
	}
	// Any other process (including uninstalling a package the inventory
	// does not hold) is outside the registered cases.
	err := fmt.Errorf("unexpected process: %s %q", name, args)
	r.t.Error(err)
	return run.Result{Err: err}
}

type npmA0Bridge struct {
	inventory  npmA0Inventory
	operations []npmA0Operation
}

var _ exec.Versioner = (*npmA0Bridge)(nil)

func (*npmA0Bridge) Kind() string                               { return "npm" }
func (*npmA0Bridge) Available(context.Context, run.Runner) bool { return true }
func (*npmA0Bridge) CanRemove() bool                            { return true }

func (*npmA0Bridge) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (*npmA0Bridge) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func (*npmA0Bridge) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	pkg, _ := mc.Config["pkg"].(string)
	if pkg == "" || intent.Identity.Package != pkg || intent.Identity.Version == "" {
		return nil, errors.New("A0 requires a concrete npm lock pin for the declared package")
	}
	resolved := intent.Clone()
	return &resolved, nil
}

func (a *npmA0Bridge) Observe(_ context.Context, _ run.Runner, _ *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	return a.observe(mc), nil
}

func (a *npmA0Bridge) InstalledVersion(_ context.Context, _ run.Runner, _ *config.Tool, mc *config.MethodCandidate) (string, error) {
	return a.observe(mc).Identity.Version, nil
}

func (a *npmA0Bridge) observe(mc *config.MethodCandidate) plan.Observation {
	observation, op := evaluateNPMA0(mc, nil, a.inventory)
	a.operations = append(a.operations, op)
	return observation
}

func (a *npmA0Bridge) InstallResolved(_ context.Context, _ run.Runner, _ *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	_, op := evaluateNPMA0(mc, resolved, a.inventory)
	a.operations = append(a.operations, op)
	a.inventory.packages[op.target.pkg] = npmA0Package{Version: op.target.version}
	return nil
}

func (a *npmA0Bridge) Remove(_ context.Context, _ run.Runner, _ *config.Tool, mc *config.MethodCandidate) error {
	pkg, _ := mc.Config["pkg"].(string)
	if _, ok := a.inventory.packages[pkg]; pkg == "" || !ok {
		return errors.New("A0 bridge removal target is not in the inventory")
	}
	a.operations = append(a.operations, npmA0Operation{
		kind: "remove", spec: pkg, target: npmA0Target{pkg: pkg},
	})
	delete(a.inventory.packages, pkg)
	return nil
}

// AdapterV2 passes a resolved plan only for installation, not inventory probes.
func evaluateNPMA0(candidate *config.MethodCandidate, install *plan.ResolvedInstallPlan, inventory npmA0Inventory) (plan.Observation, npmA0Operation) {
	if install != nil {
		identity := install.Identity
		target := npmA0Target{pkg: identity.Package, version: identity.Version, registry: identity.Registry}
		return plan.Observation{}, npmA0Operation{kind: "install", spec: target.pkg + "@" + target.version, target: target}
	}
	op := npmA0Operation{kind: "inventory"}
	if inventory.incomplete {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: "incomplete inventory capture"}, op
	}
	pkg, _ := candidate.Config["pkg"].(string)
	if installed, ok := inventory.packages[pkg]; ok {
		return plan.Observation{
			Presence:    plan.PresencePresent,
			Identity:    plan.ObservedIdentity{Package: pkg, Version: installed.Version},
			KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
		}, op
	}
	return plan.Observation{
		Presence:    plan.PresenceAbsent,
		Identity:    plan.ObservedIdentity{Package: pkg},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}, op
}
