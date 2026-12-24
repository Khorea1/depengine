package config

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/platform"
)

// B0 slice 2 (dep-1a5): composition of a handwritten IR layer over lower
// definitions, compared against an independently written TOML upper layer
// merged over the same lower layer. The lower layers are the real catalog
// recipes where the preregistration names them (shfmt, br). Selection and
// retained definitions are the observables; definitions a closed order
// does not choose stay present to explain the rejection.
//
// Lower selection-policy substitution and the shared no_strategy reason
// were promoted in later B0 slices (policy_substitution_test.go,
// shfmt_candidate_policy_baseline_test.go, exec/no_strategy_test.go).

type luaB0Merged struct {
	Projection luaB0Projection
	MethodOnly []string
}

func luaB0Merge(t *testing.T, lower, upper *Schema, tool string) luaB0Merged {
	t.Helper()
	merged := MergeLayers(lower, upper).Tools[tool]
	if merged == nil {
		t.Fatalf("merged schema has no tool %q", tool)
	}
	return luaB0Merged{Projection: luaB0Project(merged), MethodOnly: merged.MethodOnly}
}

func luaB0Recipe(t *testing.T, path string, body []byte) *Schema {
	t.Helper()
	recipe, err := ParseRecipeBytes(path, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	return recipe
}

func luaB0OracleLayer(t *testing.T, body string) *Schema {
	t.Helper()
	schema, err := ParseProjectSchemaBytes("oracle.toml", []byte(body), nil)
	if err != nil {
		t.Fatalf("oracle layer rejected: %v", err)
	}
	return schema
}

func TestLuaB0CompositionDifferential(t *testing.T) {
	shfmtRecipe, err := os.ReadFile("../../recipes/shfmt.toml")
	if err != nil {
		t.Fatal(err)
	}
	brRecipe, err := os.ReadFile("../../recipes/br.toml")
	if err != nil {
		t.Fatal(err)
	}
	goRecipe, err := ParseRecipeBytes("probe.toml", []byte(
		"recipe_version=1\n[packages.probe.go]\npkg=\"example.org/probe\"\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		lower      *Schema
		tool       string
		irUpper    *Schema
		oracleBody string
		wantSelect []string
	}{
		{
			// shfmt: the closed IR list [go] over the catalog recipe
			// selects only go; native and aur definitions are retained,
			// and the inherited method_only policy is substituted by
			// the closed order (provenance in the policy tests).
			name:  "shfmt-closed-over-catalog",
			lower: luaB0Recipe(t, "shfmt.toml", shfmtRecipe),
			tool:  "shfmt",
			irUpper: &Schema{Version: 1, Tools: map[string]*Tool{
				"shfmt": luaB0Tool("shfmt", []*MethodCandidate{
					{Kind: "go", Config: map[string]any{"pkg": "mvdan.cc/sh/v3/cmd/shfmt"}},
				}, []candidateIdentity{{"go", ""}}),
			}},
			oracleBody: "schema_version=1\n[tools.shfmt]\n" +
				"candidates=[{kind=\"go\",config={pkg=\"mvdan.cc/sh/v3/cmd/shfmt\"}}]\n" +
				"candidate_order=[{kind=\"go\"}]\n",
			wantSelect: []string{"go"},
		},
		{
			// Inverse layers: [native] in the consumer over [go] in the
			// recipe. The retained go definition must never be tried.
			name:  "native-over-go-recipe",
			lower: goRecipe,
			tool:  "probe",
			irUpper: &Schema{Version: 1, Tools: map[string]*Tool{
				"probe": luaB0Tool("probe", []*MethodCandidate{
					{Kind: "native", Config: map[string]any{"pkg": "probe"}},
				}, []candidateIdentity{{"native", ""}}),
			}},
			oracleBody: "schema_version=1\n[tools.probe]\n" +
				"candidates=[{kind=\"native\",config={pkg=\"probe\"}}]\n" +
				"candidate_order=[{kind=\"native\"}]\n",
			wantSelect: []string{"native"},
		},
		{
			// br: a closed empty IR list over the catalog recipe selects
			// nothing and retains the catalog definition. Presence of the
			// empty order survives the merge; consumers name it
			// no_strategy (exec/no_strategy_test.go).
			name:  "br-empty-over-catalog",
			lower: luaB0Recipe(t, "br.toml", brRecipe),
			tool:  "br",
			irUpper: &Schema{Version: 1, Tools: map[string]*Tool{
				"br": luaB0Tool("br", nil, []candidateIdentity{}),
			}},
			oracleBody: "schema_version=1\n[tools.br]\ncandidate_order=[]\n",
			wantSelect: nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := luaB0Merge(t, tc.lower, tc.irUpper, tc.tool)
			want := luaB0Merge(t, tc.lower, luaB0OracleLayer(t, tc.oracleBody), tc.tool)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("IR composition differs from TOML oracle\n IR:     %+v\n oracle: %+v", got, want)
			}
			var selected []string
			for _, candidate := range got.Projection.Selected {
				selected = append(selected, candidate.Kind)
			}
			if !slices.Equal(selected, tc.wantSelect) {
				t.Fatalf("selection = %v, want %v", selected, tc.wantSelect)
			}
			if !got.Projection.Closed {
				t.Fatal("closed order presence lost in merge")
			}
		})
	}
}

// Two distributions matching the same host are ambiguous before any
// network call, for the handwritten IR and the TOML oracle alike; moving
// one entry up does not give it priority. The single-match control
// specializes to that entry's asset under the common checksum policy.
func TestLuaB0DoubleDistributionAmbiguous(t *testing.T) {
	facts := &platform.Facts{OS: "linux", TargetFamily: "unix", TargetArch: "x86_64"}
	ir := &MethodCandidate{
		Kind:   "github",
		Config: map[string]any{"repo": "o/probe", "asset": "probe.tar.gz", "checksum": "sha256:auto"},
		Distributions: []Distribution{
			{When: &Condition{OS: []string{"linux"}}, Asset: AssetSelector{Template: "probe-linux.tar.gz"}, HasAsset: true},
			{When: &Condition{TargetFamily: []string{"unix"}}, Asset: AssetSelector{Template: "probe-unix.tar.gz"}, HasAsset: true},
		},
	}
	oracle := luaB0OracleLayer(t, "schema_version=1\n[tools.probe]\n"+
		"candidates=[{kind=\"github\",config={repo=\"o/probe\",asset=\"probe.tar.gz\",checksum=\"sha256:auto\","+
		"distributions=[{when={os=[\"linux\"]},asset=\"probe-linux.tar.gz\"},{when={target_family=[\"unix\"]},asset=\"probe-unix.tar.gz\"}]}}]\n"+
		"candidate_order=[{kind=\"github\"}]\n").Tools["probe"].Methods[0]
	for name, candidate := range map[string]*MethodCandidate{"ir": ir, "oracle": oracle} {
		_, err := SpecializeDistribution(candidate, facts)
		var ambiguous *AmbiguousDistributionsError
		if !errors.As(err, &ambiguous) {
			t.Fatalf("%s: double distribution error = %v, want AmbiguousDistributionsError", name, err)
		}
	}
	control := &MethodCandidate{
		Kind:   "github",
		Config: map[string]any{"repo": "o/probe", "asset": "probe.tar.gz", "checksum": "sha256:auto"},
		Distributions: []Distribution{
			{When: &Condition{OS: []string{"linux"}}, Asset: AssetSelector{Template: "probe-linux.tar.gz"}, HasAsset: true},
			{When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "probe.zip"}, HasAsset: true},
		},
	}
	specialized, err := SpecializeDistribution(control, facts)
	if err != nil {
		t.Fatal(err)
	}
	if specialized.Config["asset"] != "probe-linux.tar.gz" || specialized.Config["checksum"] != "sha256:auto" {
		t.Fatalf("single-match specialization = %v", specialized.Config)
	}
}

// The nvim sentinel (dep-1a5 B0), promoted to production: when the base
// fixes a literal checksum, a distribution that swaps the asset without
// declaring its own checksum is an error -- in specialization for the
// matched host and in ValidateEffectiveIntegrity for every distribution,
// including ones matching no current host. The controls show the shapes
// that stay legal: asset with its own literal checksum, asset with its own
// ":auto" policy, the identical asset redeclared, a when-only entry
// inheriting both, and an asset swap under a base ":auto" policy.
func TestLuaB0LiteralChecksumDistributionRejected(t *testing.T) {
	const baseDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const ownDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	windows := &platform.Facts{OS: "windows", TargetFamily: "windows", TargetArch: "x86_64"}
	candidate := func(baseChecksum string, dist Distribution) *MethodCandidate {
		return &MethodCandidate{
			Kind:          "github",
			Config:        map[string]any{"repo": "o/nvim", "asset": "nvim.tar.gz", "checksum": baseChecksum},
			Distributions: []Distribution{dist},
		}
	}
	swap := Distribution{
		When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "nvim.zip"}, HasAsset: true,
	}
	if _, err := SpecializeDistribution(candidate(baseDigest, swap), windows); err == nil ||
		!strings.Contains(err.Error(), "without declaring its own checksum") {
		t.Fatalf("asset swap under literal checksum err = %v, want rejection", err)
	}
	schema := &Schema{Version: 1, Tools: map[string]*Tool{
		"nvim": {Name: "nvim", Methods: []*MethodCandidate{candidate(baseDigest, swap)}},
	}}
	if err := ValidateEffectiveIntegrity(schema); err == nil ||
		!strings.Contains(err.Error(), "nvim.github.distributions[0].asset") {
		t.Fatalf("effective validation err = %v, want host-independent rejection", err)
	}
	paired, err := SpecializeDistribution(candidate(baseDigest, Distribution{
		When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "nvim.zip"}, HasAsset: true,
		Checksum: ownDigest, HasChecksum: true,
	}), windows)
	if err != nil || paired.Config["checksum"] != ownDigest {
		t.Fatalf("asset+own checksum = %v, %v", paired.Config, err)
	}
	auto, err := SpecializeDistribution(candidate(baseDigest, Distribution{
		When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "nvim.zip"}, HasAsset: true,
		Checksum: "sha256:auto", HasChecksum: true,
	}), windows)
	if err != nil || auto.Config["checksum"] != "sha256:auto" {
		t.Fatalf("asset+own auto policy = %v, %v", auto.Config, err)
	}
	same, err := SpecializeDistribution(candidate(baseDigest, Distribution{
		When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "nvim.tar.gz"}, HasAsset: true,
	}), windows)
	if err != nil || same.Config["checksum"] != baseDigest {
		t.Fatalf("identical asset redeclared = %v, %v", same.Config, err)
	}
	inherited, err := SpecializeDistribution(candidate(baseDigest, Distribution{
		When: &Condition{OS: []string{"windows"}},
	}), windows)
	if err != nil || inherited.Config["asset"] != "nvim.tar.gz" || inherited.Config["checksum"] != baseDigest {
		t.Fatalf("when-only inheritance = %v, %v", inherited.Config, err)
	}
	baseAuto, err := SpecializeDistribution(candidate("sha256:auto", swap), windows)
	if err != nil || baseAuto.Config["asset"] != "nvim.zip" || baseAuto.Config["checksum"] != "sha256:auto" {
		t.Fatalf("swap under base auto = %v, %v", baseAuto.Config, err)
	}
}
