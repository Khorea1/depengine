// A0 slices 1-5 compare npm adapters offline through the same executor
// contract. Slice 2 adds differential validated absence and removal; slice 3
// adds the effective scripts allowance (scoped to the inventory identity,
// including the alias form) and denied authorization (a lifecycle hook
// without --allow-arbitrary-code: the core gate refuses before any adapter
// operation, so neither path can grant itself the capability); slice 4 adds
// proven pre-mutation failure (a lock pin for a different package is refused
// before any adapter operation) and uncertain effects (the install step
// fails, whether or not the package landed: the outcome is unknown, the
// install-attempt journal is retained, and no ownership is claimed); slice 5
// adds replay (a second execution over the same state and inventory installs
// nothing again, and a replay after an uncertain outcome is blocked by the
// retained journal) and preexistence at a divergent version. Removal here is
// executor-level only (RemoveResolvedCandidate on a verified plan):
// app-level removal authorization and ownership phases are not promoted. The
// remaining preregistered case, digest, is closed by construction rather
// than promoted by this test: the npm contract has no digest field, and
// recipe/descriptor digest admission is an app/lock-layer gate with no
// executor seam for the bridge, so proving it here would compare the gate
// against itself. The gate is pinned where it lives: a divergent or missing
// catalog recipe digest fails closed in
// TestLuaB0RecipeDigestDivergentFailsClosed
// (internal/lock/lua_b0_lock_test.go), with frozen v1/v2 coverage in
// internal/lock/recipe_digest_test.go. A0 is therefore 12/12 by decision,
// 11 of them by differential promotion.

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
	// scripts is the identity whose install-time lifecycle scripts the
	// operation allows (npm --allow-scripts=<identity>); empty when the
	// operation allows none. It is part of the compared outcome, not just
	// argv: widening it to another package changes the effective effect.
	scripts string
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
	// attempt reports a retained unresolved install-attempt journal entry
	// for the tool: the durable marker that blocks silent retry/adoption
	// after an uncertain install outcome.
	attempt bool
}

func npmA0Document(t *testing.T, pkg string) plan.LockDocument {
	t.Helper()
	envelope, err := lock.NewUniversal(plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{{
		Version:   plan.CurrentLockVersion,
		Tool:      plan.ToolIdentity{Name: "probe"},
		Candidate: plan.CandidateIdentity{Method: "npm", Explicit: true},
		Stability: plan.LockImmutable,
		Identity:  plan.LockIdentity{Package: pkg, Version: "1.2.3", Registry: "https://registry.example.test/"},
	}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	document, err := envelope.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	return document
}

func TestNPMA0Differential(t *testing.T) {
	document := npmA0Document(t, "@scope/cli")

	wantTarget := npmA0Target{pkg: "@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"}
	for _, tc := range []struct {
		name      string
		input     npmA0Inventory
		want      npmA0Result
		wantError string
	}{
		{
			name:  "install pinned scoped package from empty inventory",
			input: npmA0Inventory{packages: map[string]npmA0Package{}},
			want: npmA0Result{
				target: wantTarget,
				operations: []npmA0Operation{
					{kind: "inventory"},
					{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget, scripts: "@scope/cli"},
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
					{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget, scripts: "@scope/cli"},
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
			wantError: "desired state broken",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var real, modeled npmA0Result
			t.Run("base", func(t *testing.T) {
				inventory := npmA0Inventory{packages: maps.Clone(tc.input.packages), incomplete: tc.input.incomplete}
				runner := &npmA0Runner{t: t, inventory: &inventory}
				real = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{wantError: tc.wantError})
				real.operations, real.inventory = runner.operations, inventory.packages
				assertNPMA0Result(t, real, tc.want)
			})
			t.Run("bridge", func(t *testing.T) {
				bridge := &npmA0Bridge{inventory: npmA0Inventory{packages: maps.Clone(tc.input.packages), incomplete: tc.input.incomplete}}
				modeled = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{wantError: tc.wantError})
				modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
				assertNPMA0Result(t, modeled, tc.want)
			})
			if !reflect.DeepEqual(modeled, real) {
				t.Errorf("npm differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
			}
		})
	}
}

// Scripts and effective effect, alias form: the declared package is an npm
// alias (probe@npm:@scope/cli), so the inventory identity is "probe" and the
// lifecycle-scripts allowance must be scoped to exactly that identity — not
// to the aliased target package, not to the unrelated package already
// installed, and not widened. Both paths install once, land the package
// under the alias identity, and preserve the unrelated package.
func TestNPMA0DifferentialScriptsAlias(t *testing.T) {
	const schema = `schema_version = 1

[tools.probe]
method_only = ["npm"]

[tools.probe.npm]
pkg = "probe@npm:@scope/cli"
registry = "https://registry.example.test/"
`
	document := npmA0Document(t, "probe@npm:@scope/cli")
	want := npmA0Result{
		target: npmA0Target{pkg: "probe@npm:@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"},
		operations: []npmA0Operation{
			{kind: "inventory"},
			{kind: "install", spec: "probe@npm:@scope/cli@1.2.3", target: npmA0Target{pkg: "probe@npm:@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"}, scripts: "probe"},
			{kind: "inventory"},
			{kind: "inventory"},
		},
		inventory: map[string]npmA0Package{
			"unrelated": {Version: "9.0.0"},
			"probe":     {Version: "1.2.3"},
		},
		status:    exec.StatusInstalled,
		committed: true,
		ownership: "managed",
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
	}
	var real, modeled npmA0Result
	t.Run("base", func(t *testing.T) {
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		real = runNPMA0(t, schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{})
		real.operations, real.inventory = runner.operations, inventory.packages
		assertNPMA0Result(t, real, want)
	})
	t.Run("bridge", func(t *testing.T) {
		bridge := &npmA0Bridge{inventory: initial()}
		modeled = runNPMA0(t, schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{})
		modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
		assertNPMA0Result(t, modeled, want)
	})
	if !reflect.DeepEqual(modeled, real) {
		t.Errorf("npm scripts/alias differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
	}
}

// Denied authorization: the same pinned npm candidate carrying a lifecycle
// hook, executed without --allow-arbitrary-code. The gate is the core's, not
// the adapter's: both paths are refused before any adapter operation (no
// inventory probe, no install), durable state is unchanged, and the
// unrelated package is untouched. A bridge that could grant itself the
// capability would show operations here.
func TestNPMA0DifferentialAuthorizationDenied(t *testing.T) {
	const schema = `schema_version = 1

[tools.probe]
method_only = ["npm"]

[tools.probe.npm]
pkg = "@scope/cli"
registry = "https://registry.example.test/"
post_install = "echo probe"
`
	document := npmA0Document(t, "@scope/cli")
	want := npmA0Result{
		inventory: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}},
		status:    exec.StatusFailed,
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
	}
	var real, modeled npmA0Result
	t.Run("base", func(t *testing.T) {
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		real = runNPMA0(t, schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{wantError: "requires --allow-arbitrary-code"})
		real.operations, real.inventory = runner.operations, inventory.packages
		assertNPMA0Result(t, real, want)
	})
	t.Run("bridge", func(t *testing.T) {
		bridge := &npmA0Bridge{inventory: initial()}
		modeled = runNPMA0(t, schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{wantError: "requires --allow-arbitrary-code"})
		modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
		assertNPMA0Result(t, modeled, want)
	})
	if !reflect.DeepEqual(modeled, real) {
		t.Errorf("npm authorization differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
	}
}

// Proven pre-mutation failure: the lock pin names a different package than
// the schema declares. Both paths refuse before any adapter operation — no
// inventory probe, no install of either the declared or the pinned package —
// durable state is unchanged, and the unrelated package is untouched. The
// failure is proven pre-mutation by the empty operation list, not assumed
// from the error.
func TestNPMA0DifferentialPreMutationFailure(t *testing.T) {
	document := npmA0Document(t, "@other/cli")
	// The reported target is the declared package with no version: the
	// mismatched pin is refused, never adopted or installed.
	want := npmA0Result{
		target:    npmA0Target{pkg: "@scope/cli", registry: "https://registry.example.test/"},
		inventory: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}},
		status:    exec.StatusFailed,
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
	}
	var real, modeled npmA0Result
	t.Run("base", func(t *testing.T) {
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		real = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{wantError: "frozen lock: resolved plan does not match immutable lock: known package identity changed"})
		real.operations, real.inventory = runner.operations, inventory.packages
		assertNPMA0Result(t, real, want)
	})
	t.Run("bridge", func(t *testing.T) {
		bridge := &npmA0Bridge{inventory: initial()}
		modeled = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{wantError: "frozen lock: resolved plan does not match immutable lock: known package identity changed"})
		modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
		assertNPMA0Result(t, modeled, want)
	})
	if !reflect.DeepEqual(modeled, real) {
		t.Errorf("npm pre-mutation differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
	}
}

// Uncertain effects: the install step fails. Whether the package landed
// anyway or never landed, neither path may claim success or ownership, fall
// back, or silently retry: the outcome is reported unknown, the
// install-attempt journal is retained for operator reconciliation, and the
// inventory is exactly what the failed step left behind. The pair differs
// only in the final inventory; every other observable is identical, which
// is the point — the executor cannot distinguish them from the failure.
func TestNPMA0DifferentialUncertainEffect(t *testing.T) {
	document := npmA0Document(t, "@scope/cli")
	wantTarget := npmA0Target{pkg: "@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"}
	for _, tc := range []struct {
		name      string
		lands     bool
		inventory map[string]npmA0Package
	}{
		{
			name:  "install fails after the package landed",
			lands: true,
			inventory: map[string]npmA0Package{
				"unrelated":  {Version: "9.0.0"},
				"@scope/cli": {Version: "1.2.3"},
			},
		},
		{
			name:      "install fails before the package landed",
			lands:     false,
			inventory: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := npmA0Result{
				target: wantTarget,
				operations: []npmA0Operation{
					{kind: "inventory"},
					{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget, scripts: "@scope/cli"},
				},
				inventory: tc.inventory,
				status:    exec.StatusFailed,
				attempt:   true,
			}
			opts := npmA0RunOptions{wantError: "install outcome unknown", journal: true}
			initial := func() npmA0Inventory {
				return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
			}
			var real, modeled npmA0Result
			t.Run("base", func(t *testing.T) {
				inventory := initial()
				runner := &npmA0Runner{t: t, inventory: &inventory, installFails: true, installLands: tc.lands}
				real = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, opts)
				real.operations, real.inventory = runner.operations, inventory.packages
				assertNPMA0Result(t, real, want)
			})
			t.Run("bridge", func(t *testing.T) {
				bridge := &npmA0Bridge{inventory: initial(), installFails: true, installLands: tc.lands}
				modeled = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, opts)
				modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
				assertNPMA0Result(t, modeled, want)
			})
			if !reflect.DeepEqual(modeled, real) {
				t.Errorf("npm uncertain-effect differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
			}
		})
	}
}

// Replay: executing the same pinned declaration twice over the same durable
// state and inventory. The first run installs and claims managed ownership;
// the replay installs nothing again, reports the tool already present, and
// ownership stays managed — replayed evidence is not a second mutation.
func TestNPMA0DifferentialReplay(t *testing.T) {
	document := npmA0Document(t, "@scope/cli")
	wantTarget := npmA0Target{pkg: "@scope/cli", version: "1.2.3", registry: "https://registry.example.test/"}
	wantFirst := npmA0Result{
		target: wantTarget,
		operations: []npmA0Operation{
			{kind: "inventory"},
			{kind: "install", spec: "@scope/cli@1.2.3", target: wantTarget, scripts: "@scope/cli"},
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
	}
	wantReplay := npmA0Result{
		target:     wantTarget,
		operations: []npmA0Operation{{kind: "inventory"}, {kind: "inventory"}},
		inventory: map[string]npmA0Package{
			"unrelated":  {Version: "9.0.0"},
			"@scope/cli": {Version: "1.2.3"},
		},
		status:    exec.StatusAlready,
		ownership: "managed",
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
	}
	var realFirst, realReplay, modeledFirst, modeledReplay npmA0Result
	t.Run("base", func(t *testing.T) {
		home := t.TempDir()
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		realFirst = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{home: home, initState: true})
		realFirst.operations, realFirst.inventory = runner.operations, maps.Clone(inventory.packages)
		assertNPMA0Result(t, realFirst, wantFirst)
		runner.operations = nil
		realReplay = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{home: home})
		realReplay.operations, realReplay.inventory = runner.operations, inventory.packages
		assertNPMA0Result(t, realReplay, wantReplay)
	})
	t.Run("bridge", func(t *testing.T) {
		home := t.TempDir()
		bridge := &npmA0Bridge{inventory: initial()}
		modeledFirst = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{home: home, initState: true})
		modeledFirst.operations, modeledFirst.inventory = bridge.operations, maps.Clone(bridge.inventory.packages)
		assertNPMA0Result(t, modeledFirst, wantFirst)
		bridge.operations = nil
		modeledReplay = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{home: home})
		modeledReplay.operations, modeledReplay.inventory = bridge.operations, bridge.inventory.packages
		assertNPMA0Result(t, modeledReplay, wantReplay)
	})
	if !reflect.DeepEqual(modeledFirst, realFirst) || !reflect.DeepEqual(modeledReplay, realReplay) {
		t.Errorf("npm replay differential mismatch:\n bridge %+v / %+v\n   base %+v / %+v", modeledFirst, modeledReplay, realFirst, realReplay)
	}
}

// Replay after an uncertain outcome: the retained install-attempt journal
// blocks the second execution outright — zero new adapter operations, no
// silent retry or adoption of whatever the failed step left behind, in both
// paths, whether the package landed or not.
func TestNPMA0DifferentialReplayAfterUncertain(t *testing.T) {
	document := npmA0Document(t, "@scope/cli")
	for _, lands := range []bool{true, false} {
		name := "package never landed"
		if lands {
			name = "package landed anyway"
		}
		t.Run(name, func(t *testing.T) {
			initial := func() npmA0Inventory {
				return npmA0Inventory{packages: map[string]npmA0Package{"unrelated": {Version: "9.0.0"}}}
			}
			wantReplay := npmA0Result{status: exec.StatusFailed, attempt: true}
			t.Run("base", func(t *testing.T) {
				home := t.TempDir()
				inventory := initial()
				runner := &npmA0Runner{t: t, inventory: &inventory, installFails: true, installLands: lands}
				runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{home: home, initState: true, wantError: "install outcome unknown", journal: true})
				runner.operations = nil
				runner.installFails = false
				got := runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{home: home, wantExecuteError: "unresolved install attempt"})
				got.operations, got.inventory = runner.operations, inventory.packages
				want := wantReplay
				want.inventory = inventory.packages
				assertNPMA0Result(t, got, want)
			})
			t.Run("bridge", func(t *testing.T) {
				home := t.TempDir()
				bridge := &npmA0Bridge{inventory: initial(), installFails: true, installLands: lands}
				runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{home: home, initState: true, wantError: "install outcome unknown", journal: true})
				bridge.operations = nil
				bridge.installFails = false
				got := runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{home: home, wantExecuteError: "unresolved install attempt"})
				got.operations, got.inventory = bridge.operations, bridge.inventory.packages
				want := wantReplay
				want.inventory = bridge.inventory.packages
				assertNPMA0Result(t, got, want)
			})
		})
	}
}

// Preexistence at a divergent version: the package is already installed at
// 0.9.0 before depengine ever tracked it, and the pin demands 1.2.3. Both
// paths refuse: replacement requires tracked state, so preexistence is not
// ownership and the divergent package is not overwritten, adopted, or
// reported as success. The inventory is exactly as found. (Exact-version
// presence, by contrast, is observed-only without mutation — slice 1.)
func TestNPMA0DifferentialPreexistenceDivergent(t *testing.T) {
	document := npmA0Document(t, "@scope/cli")
	want := npmA0Result{
		operations: []npmA0Operation{{kind: "inventory"}},
		inventory: map[string]npmA0Package{
			"unrelated":  {Version: "9.0.0"},
			"@scope/cli": {Version: "0.9.0"},
		},
		status: exec.StatusFailed,
	}
	initial := func() npmA0Inventory {
		return npmA0Inventory{packages: map[string]npmA0Package{
			"unrelated":  {Version: "9.0.0"},
			"@scope/cli": {Version: "0.9.0"},
		}}
	}
	var real, modeled npmA0Result
	t.Run("base", func(t *testing.T) {
		inventory := initial()
		runner := &npmA0Runner{t: t, inventory: &inventory}
		real = runNPMA0(t, npmA0Schema, document, ecosystem.NewBaseAdapter(ecosystem.Configs["npm"]), runner, npmA0RunOptions{wantError: "replacement requires tracked state"})
		real.operations, real.inventory = runner.operations, inventory.packages
		assertNPMA0Result(t, real, want)
	})
	t.Run("bridge", func(t *testing.T) {
		bridge := &npmA0Bridge{inventory: initial()}
		modeled = runNPMA0(t, npmA0Schema, document, bridge, &npmA0Runner{t: t}, npmA0RunOptions{wantError: "replacement requires tracked state"})
		modeled.operations, modeled.inventory = bridge.operations, bridge.inventory.packages
		assertNPMA0Result(t, modeled, want)
	})
	if !reflect.DeepEqual(modeled, real) {
		t.Errorf("npm preexistence differential mismatch:\n bridge %+v\n   base %+v", modeled, real)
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

type npmA0RunOptions struct {
	wantError string
	// journal permits (and the result reports) a retained install-attempt
	// journal entry instead of requiring durable state to be unchanged.
	journal bool
	// home, when set, reuses this directory (and its durable state) instead
	// of a fresh one; initState controls whether empty state is seeded.
	// Replay runs share a home: the first seeds, the second must not reset.
	home      string
	initState bool
	// wantExecuteError expects Execute itself to refuse (no tool report),
	// as the retained-journal replay guard does.
	wantExecuteError string
}

func runNPMA0(t *testing.T, schemaText string, document plan.LockDocument, adapter exec.AdapterV2, runner run.Runner, opts npmA0RunOptions) npmA0Result {
	t.Helper()
	dir := opts.home
	if dir == "" {
		dir = t.TempDir()
		opts.initState = true
	}
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))

	schemaPath := filepath.Join(dir, "schema.toml")
	schema, err := config.ParseProjectSchemaBytes(schemaPath, []byte(schemaText), nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.initState {
		if err := state.Save(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{}}); err != nil {
			t.Fatal(err)
		}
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
	if opts.wantExecuteError != "" {
		if err == nil || !strings.Contains(err.Error(), opts.wantExecuteError) {
			t.Fatalf("expected Execute refusal containing %q, got report=%+v err=%v", opts.wantExecuteError, report, err)
		}
		after, loadErr := state.Load()
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		_, attempt := after.InstallAttempts["probe"]
		return npmA0Result{status: exec.StatusFailed, attempt: attempt}
	}
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("expected one tool result, got %+v", report.Tools)
	}
	result := report.Tools[0]
	if result.Tool != "probe" {
		t.Fatalf("expected probe result: %+v", result)
	}
	// A core authorization refusal happens before candidate resolution, so
	// it carries no method kind or plan intent; every other outcome must.
	denied := strings.Contains(opts.wantError, "--allow-arbitrary-code") || strings.Contains(opts.wantError, "replacement requires tracked state")
	if !denied && result.MethodKind != "npm" {
		t.Fatalf("expected resolved npm result: %+v", result)
	}
	// A failed install attempt reports its plan intent on the method
	// attempt, not on the tool result.
	intent := result.PlanIntent
	if intent == nil && len(result.Methods) == 1 {
		intent = result.Methods[0].PlanIntent
	}
	if !denied && intent == nil {
		t.Fatalf("expected resolved npm result: %+v", result)
	}
	after, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if opts.wantError != "" {
		if !strings.Contains(result.Error, opts.wantError) {
			t.Fatalf("expected error containing %q: %+v", opts.wantError, result)
		}
		if !opts.journal && !reflect.DeepEqual(after, before) {
			t.Fatalf("failed outcome changed durable state:\n got %+v\nwant %+v", after, before)
		}
	} else if result.Error != "" {
		t.Fatalf("unexpected npm failure: %s", result.Error)
	}
	if len(after.OwnedResources)+len(after.PreparationPlans)+len(after.ReplacementTransactions) != 0 {
		t.Fatalf("unexpected resource ownership or pending mutation: %+v", after)
	}
	if len(after.InstallAttempts) > 1 {
		t.Fatalf("unexpected install attempts: %+v", after.InstallAttempts)
	}

	var target npmA0Target
	if intent != nil {
		identity := intent.Identity
		target = npmA0Target{pkg: identity.Package, version: identity.Version, registry: identity.Registry}
	}
	_, attempt := after.InstallAttempts["probe"]
	got := npmA0Result{target: target, status: result.Status, committed: result.InstallCommitted, attempt: attempt}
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
	// installFails makes the install command exit nonzero; installLands
	// controls whether the package nevertheless lands in the inventory
	// (the uncertain-effect pair: failure after vs before the effect).
	installFails bool
	installLands bool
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
			if at := strings.LastIndexByte(args[2], '@'); at > 0 && at < len(args[2])-1 {
				if scripts, ok := strings.CutPrefix(args[5], "--allow-scripts="); ok && scripts != "" {
					target := npmA0Target{pkg: args[2][:at], version: args[2][at+1:], registry: args[4]}
					r.operations = append(r.operations, npmA0Operation{kind: "install", spec: args[2], target: target, scripts: scripts})
					if r.installFails && !r.installLands {
						return run.Result{ExitCode: 1, Stderr: []byte("simulated install failure")}
					}
					// The package lands under the inventory identity the
					// scripts allowance names (the alias, for alias specs).
					r.inventory.packages[scripts] = npmA0Package{Version: target.version}
					if r.installFails {
						return run.Result{ExitCode: 1, Stderr: []byte("simulated install failure")}
					}
					return run.Result{}
				}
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
	// installFails/installLands mirror the runner's uncertain-effect modes.
	installFails bool
	installLands bool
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
	if a.installFails && !a.installLands {
		return errors.New("simulated install failure")
	}
	a.inventory.packages[op.scripts] = npmA0Package{Version: op.target.version}
	if a.installFails {
		return errors.New("simulated install failure")
	}
	return nil
}

// npmA0InventoryName is the bridge's own derivation of the inventory
// identity for a declared package: an alias spec (name@npm:target) installs
// under the alias name; any other spec installs under itself. It does not
// reuse the real adapter's helper.
func npmA0InventoryName(pkg string) string {
	if alias, _, ok := strings.Cut(pkg, "@npm:"); ok {
		return alias
	}
	return pkg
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
		return plan.Observation{}, npmA0Operation{kind: "install", spec: target.pkg + "@" + target.version, target: target, scripts: npmA0InventoryName(target.pkg)}
	}
	op := npmA0Operation{kind: "inventory"}
	if inventory.incomplete {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: "incomplete inventory capture"}, op
	}
	pkg, _ := candidate.Config["pkg"].(string)
	if installed, ok := inventory.packages[npmA0InventoryName(pkg)]; ok {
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
