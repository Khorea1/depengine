package config

import (
	"reflect"
	"testing"
)

// B0 slice 1 (dep-1a5): handwritten IR records for the ratified v0
// strategies shape, compared against independently written TOML oracles
// (candidates + candidate_order). No Lua reader, VM or lowering code exists;
// the IR fixtures below are the lowering output written by hand, and the
// oracle is never derived from them. The compared observable is the
// selection projection: closed-order presence, selected identities in
// order, typed fields (when/requires/distributions) and Config. Typed
// fields must not be duplicated inside Config. Lowering rules that only
// exist as v0 text today (completing an omitted pkg with the tool name,
// applying a method default when) are fixture inputs here, not
// transformations under test: what is proven is that the completed IR is
// observably identical to the explicit TOML declaration.
//
// Not promoted by this slice: composition with lower layers (shfmt/br),
// lock identity and frozen reads (fzf), the shared no_strategy consumer
// reason for an empty list, and reader-side validation. The v0 sentinels
// that are stricter than the TOML oracle (unknown pkg_overrides manager,
// go without pkg, empty pkg_overrides map) are pinned as a baseline gap in
// TestLuaB0SentinelsStricterThanTOML: a future lowering validator must
// reject them, and flipping that test is the deliberate signal.

type luaB0Candidate struct {
	Kind          string
	Label         string
	Inferred      bool
	Config        map[string]any
	When          *Condition
	Requires      []string
	Distributions []Distribution
}

type luaB0Projection struct {
	Closed   bool
	Selected []luaB0Candidate
	Retained []string // every defined identity, kind/label, in definition order
}

func luaB0Project(tool *Tool) luaB0Projection {
	proj := luaB0Projection{Closed: tool.HasClosedCandidateOrder()}
	for _, method := range tool.Methods {
		proj.Retained = append(proj.Retained, method.Kind+"/"+method.Label)
	}
	for _, method := range SelectMethods(tool, []string{"native", "aur", "cargo", "pipx", "uv", "go", "github", "http"}, "native") {
		proj.Selected = append(proj.Selected, luaB0Candidate{
			Kind: method.Kind, Label: method.Label, Inferred: method.Inferred,
			Config: method.Config, When: method.When, Requires: method.Requires,
			Distributions: method.Distributions,
		})
	}
	return proj
}

func luaB0Tool(name string, methods []*MethodCandidate, order []candidateIdentity) *Tool {
	return &Tool{
		Name: name, Methods: methods,
		closedCandidates: order, hasClosedCandidates: true,
	}
}

func TestLuaB0LoweringDifferential(t *testing.T) {
	archDefault := &Condition{DistroFamily: []string{"arch"}}
	notAndroid := false
	for _, tc := range []struct {
		name   string
		ir     *Tool
		oracle string
	}{
		{
			// black: pipx and uv written without pkg lower to pkg = name (fixture input); the
			// written order (uv first) is the preference, not declaration
			// or alphabetical order.
			name: "black",
			ir: luaB0Tool("black", []*MethodCandidate{
				{Kind: "pipx", Config: map[string]any{"pkg": "black"}},
				{Kind: "uv", Config: map[string]any{"pkg": "black"}},
			}, []candidateIdentity{{"uv", ""}, {"pipx", ""}}),
			oracle: "schema_version=1\n[tools.black]\n" +
				"candidates=[{kind=\"pipx\",config={pkg=\"black\"}},{kind=\"uv\",config={pkg=\"black\"}}]\n" +
				"candidate_order=[{kind=\"uv\"},{kind=\"pipx\"}]\n",
		},
		{
			// tldr: an explicit pkg differing from the tool name is kept
			// verbatim in both methods; completion never overwrites it.
			name: "tldr",
			ir: luaB0Tool("tldr", []*MethodCandidate{
				{Kind: "pipx", Config: map[string]any{"pkg": "tealdeer"}},
				{Kind: "uv", Config: map[string]any{"pkg": "tealdeer"}},
			}, []candidateIdentity{{"pipx", ""}, {"uv", ""}}),
			oracle: "schema_version=1\n[tools.tldr]\n" +
				"candidates=[{kind=\"pipx\",config={pkg=\"tealdeer\"}},{kind=\"uv\",config={pkg=\"tealdeer\"}}]\n" +
				"candidate_order=[{kind=\"pipx\"},{kind=\"uv\"}]\n",
		},
		{
			// fd: native pkg with pkg_overrides exceptions, aur without
			// pkg lowered to the tool name (fixture input) and carrying the default
			// Arch condition, cargo with its own package name.
			name: "fd",
			ir: luaB0Tool("fd", []*MethodCandidate{
				{Kind: "native", Config: map[string]any{
					"pkg": "fd", "pkg_overrides": map[string]any{"apt": "fd-find", "emerge": "sys-apps/fd", "winget": "sharkdp.fd"},
				}},
				{Kind: "aur", When: archDefault, Config: map[string]any{"pkg": "fd"}},
				{Kind: "cargo", Config: map[string]any{"pkg": "fd-find"}},
			}, []candidateIdentity{{"native", ""}, {"aur", ""}, {"cargo", ""}}),
			oracle: "schema_version=1\n[tools.fd]\n" +
				"candidates=[{kind=\"native\",config={pkg=\"fd\",pkg_overrides={apt=\"fd-find\",emerge=\"sys-apps/fd\",winget=\"sharkdp.fd\"}}}," +
				"{kind=\"aur\",config={pkg=\"fd\"}},{kind=\"cargo\",config={pkg=\"fd-find\"}}]\n" +
				"candidate_order=[{kind=\"native\"},{kind=\"aur\"},{kind=\"cargo\"}]\n",
		},
		{
			// golang: native with only pkg_overrides covers just the
			// listed managers; no general pkg is invented.
			name: "golang",
			ir: luaB0Tool("golang", []*MethodCandidate{
				{Kind: "native", Config: map[string]any{
					"pkg_overrides": map[string]any{"apt": "golang-go", "pacman": "go"},
				}},
			}, []candidateIdentity{{"native", ""}}),
			oracle: "schema_version=1\n[tools.golang]\n" +
				"candidates=[{kind=\"native\",config={pkg_overrides={apt=\"golang-go\",pacman=\"go\"}}}]\n" +
				"candidate_order=[{kind=\"native\"}]\n",
		},
		{
			// usql: a written when replaces the aur default condition
			// instead of being added to it.
			name: "usql",
			ir: luaB0Tool("usql", []*MethodCandidate{
				{Kind: "aur", When: &Condition{OS: []string{"linux"}}, Config: map[string]any{"pkg": "usql"}},
			}, []candidateIdentity{{"aur", ""}}),
			oracle: "schema_version=1\n[tools.usql]\n" +
				"candidates=[{kind=\"aur\",config={pkg=\"usql\",when={os=[\"linux\"]}}}]\n" +
				"candidate_order=[{kind=\"aur\"}]\n",
		},
		{
			// Two github identities distinguished only by label; inverting
			// the order changes preference only. The base asset regex form
			// stays a Config value, the string form stays a string.
			name: "github-labels",
			ir: luaB0Tool("probe", []*MethodCandidate{
				{Kind: "github", Config: map[string]any{"repo": "o/probe", "asset": map[string]any{"regex": "probe-.*$"}}},
				{Kind: "github", Label: "mirror", Config: map[string]any{"repo": "o/probe", "asset": "probe.tar.gz"}},
			}, []candidateIdentity{{"github", "mirror"}, {"github", ""}}),
			oracle: "schema_version=1\n[tools.probe]\n" +
				"candidates=[{kind=\"github\",config={repo=\"o/probe\",asset={regex=\"probe-.*$\"}}}," +
				"{kind=\"github\",label=\"mirror\",config={repo=\"o/probe\",asset=\"probe.tar.gz\"}}]\n" +
				"candidate_order=[{kind=\"github\",label=\"mirror\"},{kind=\"github\"}]\n",
		},
		{
			// requires is a typed field of the candidate, never duplicated
			// into Config.
			name: "requires-typed",
			ir: luaB0Tool("probe", []*MethodCandidate{
				{Kind: "cargo", Requires: []string{"helper"}, Config: map[string]any{"pkg": "probe"}},
			}, []candidateIdentity{{"cargo", ""}}),
			oracle: "schema_version=1\n[tools.probe]\n" +
				"candidates=[{kind=\"cargo\",config={pkg=\"probe\",requires=[\"helper\"]}}]\n" +
				"candidate_order=[{kind=\"cargo\"}]\n",
		},
		{
			// distributions: presence survives lowering. is_android=false,
			// strip_components=0 and entrypoints={} are present values that
			// replace the base; the windows entry inherits everything but
			// its asset. The base checksum policy (sha256:auto) is common.
			name: "distributions-presence",
			ir: luaB0Tool("br", []*MethodCandidate{
				{Kind: "github",
					Config: map[string]any{"repo": "o/br", "asset": "br.tar.gz", "checksum": "sha256:auto"},
					Distributions: []Distribution{
						{When: &Condition{IsAndroid: &notAndroid}, StripComponents: 0, HasStripComponents: true, Entrypoints: map[string]string{}},
						{When: &Condition{OS: []string{"windows"}}, Asset: AssetSelector{Template: "br.zip"}, HasAsset: true},
					}},
			}, []candidateIdentity{{"github", ""}}),
			oracle: "schema_version=1\n[tools.br]\n" +
				"candidates=[{kind=\"github\",config={repo=\"o/br\",asset=\"br.tar.gz\",checksum=\"sha256:auto\"," +
				"distributions=[{when={is_android=false},strip_components=0,entrypoints={}},{when={os=[\"windows\"]},asset=\"br.zip\"}]}}]\n" +
				"candidate_order=[{kind=\"github\"}]\n",
		},
		{
			// strategies = {}: the closed empty order is present and
			// selects nothing, while the lower definition is retained.
			// This pins presence only; the shared no_strategy consumer
			// reason (why/install/update/frozen) is not promoted here.
			name: "empty-closed",
			ir: luaB0Tool("probe", []*MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "probe"}},
			}, []candidateIdentity{}),
			oracle: "schema_version=1\n[tools.probe]\n" +
				"candidates=[{kind=\"native\",config={pkg=\"probe\"}}]\n" +
				"candidate_order=[]\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := ParseProjectSchemaBytes(tc.name+".toml", []byte(tc.oracle), nil)
			if err != nil {
				t.Fatalf("oracle rejected: %v", err)
			}
			oracleTool := schema.Tools[tc.ir.Name]
			if oracleTool == nil {
				t.Fatalf("oracle has no tool %q", tc.ir.Name)
			}
			got, want := luaB0Project(tc.ir), luaB0Project(oracleTool)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("IR projection differs from TOML oracle\n IR:     %+v\n oracle: %+v", got, want)
			}
			for _, selected := range got.Selected {
				for _, typed := range []string{"kind", "label", "when", "requires", "distributions"} {
					if _, duplicated := selected.Config[typed]; duplicated {
						t.Fatalf("typed field %q duplicated in Config of %s/%s", typed, selected.Kind, selected.Label)
					}
				}
			}
		})
	}
}

// The empty closed order is presence, not absence: the same retained
// definition without a closed order still selects, so len(Methods) or zero
// matches alone cannot identify the deliberate empty list.
func TestLuaB0EmptyClosedVersusAbsentOrder(t *testing.T) {
	methods := func() []*MethodCandidate {
		return []*MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "probe"}}}
	}
	closed := luaB0Tool("probe", methods(), []candidateIdentity{})
	if !closed.HasClosedCandidateOrder() || len(SelectMethods(closed, []string{"native"}, "native")) != 0 {
		t.Fatal("closed empty order must be present and select nothing")
	}
	open := &Tool{Name: "probe", Methods: methods()}
	if open.HasClosedCandidateOrder() || len(SelectMethods(open, []string{"native"}, "native")) != 1 {
		t.Fatal("absent order must stay open and select the definition")
	}
}

// Oracle-side rejections the lowering validator can rely on the existing
// contract for: duplicate (method, label) identity and the http asset
// regex form (accepted only for github).
func TestLuaB0OracleRejections(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"duplicate-identity", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"go\",config={pkg=\"x\"}},{kind=\"go\",config={pkg=\"y\"}}]\ncandidate_order=[{kind=\"go\"}]\n"},
		{"empty-label", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"go\",label=\"\",config={pkg=\"x\"}}]\ncandidate_order=[{kind=\"go\"}]\n"},
		{"http-asset-regex", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"http\",config={url=\"https://e.test/x\",asset={regex=\"x.*$\"}}}]\ncandidate_order=[{kind=\"http\"}]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseProjectSchemaBytes(tc.name+".toml", []byte(tc.body), nil); err == nil {
				t.Fatal("oracle accepted a declaration v0 rejects")
			}
		})
	}
}

// Current TOML baseline, not the desired v0 contract: these sentinels are
// stricter in v0 than in the TOML oracle, so equivalence with TOML cannot
// prove them. A lowering validator must reject an unknown pkg_overrides
// manager on any host, a go strategy without pkg, and a native strategy
// whose only target is an empty pkg_overrides map. This test pins the gap
// so closing it is a deliberate, visible change.
func TestLuaB0SentinelsStricterThanTOML(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"unknown-manager", "schema_version=1\n[tools.fd]\ncandidates=[{kind=\"native\",config={pkg_overrides={pacamn=\"fd\"}}}]\ncandidate_order=[{kind=\"native\"}]\n"},
		{"go-without-pkg", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"go\",config={}}]\ncandidate_order=[{kind=\"go\"}]\n"},
		{"empty-pkg-overrides", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"native\",config={pkg_overrides={}}}]\ncandidate_order=[{kind=\"native\"}]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseProjectSchemaBytes(tc.name+".toml", []byte(tc.body), nil); err != nil {
				t.Fatalf("TOML baseline changed; re-evaluate the v0 gap: %v", err)
			}
		})
	}
}
