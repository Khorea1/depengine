package lock

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

// B0 slice 3 (dep-1a5): lock observables for handwritten IR. Two
// preregistered cases that need the lock layer, not selection:
//
//   - fzf: the same methods, packages and selection order written as
//     explicit candidates (the IR lowering target) do not consume a lock
//     written for the legacy declaration, because the intent hash covers
//     the candidate definition sequence and the two representations
//     define it differently. Reauthorship needs a new lock; no label or
//     provenance field is invented to paper over it. Inferred native
//     materialized as explicit is likewise an identity change, pinned
//     separately below.
//   - digest: a catalog recipe digest that diverges from the lock (or is
//     missing from it) fails closed. This is the honest seam for the
//     preregistered digest case at the B0 layer: the digest binds the
//     declaration that produced the lock, and the IR schema carries it
//     as recipe origin exactly like a catalog-resolved schema.
//
// Not promoted: the shared no_strategy consumer reason, policy
// substitution in composition, and any automatic conversion of an old
// lock or state.

func luaB0FzfIR() *config.Schema {
	return &config.Schema{Version: 1, Tools: map[string]*config.Tool{
		"fzf": {Name: "fzf", Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "fzf"}},
			{Kind: "aur", When: &config.Condition{DistroFamily: []string{"arch"}}, Config: map[string]any{"pkg": "fzf"}},
			{Kind: "go", Config: map[string]any{"pkg": "github.com/junegunn/fzf"}},
		}},
	}}
}

func luaB0Parse(t *testing.T, body string) *config.Schema {
	t.Helper()
	schema, err := config.ParseProjectSchemaBytes("oracle.toml", []byte(body), nil)
	if err != nil {
		t.Fatalf("oracle rejected: %v", err)
	}
	return schema
}

func TestLuaB0FzfOldLockRejected(t *testing.T) {
	legacy := luaB0Parse(t, "schema_version=1\n[tools.fzf]\n"+
		"method_only=[\"native\",\"aur\",\"go\"]\n"+
		"native={pkg=\"fzf\"}\naur={pkg=\"fzf\"}\ngo={pkg=\"github.com/junegunn/fzf\"}\n")
	explicit := luaB0Parse(t, "schema_version=1\n[tools.fzf]\n"+
		"candidates=[{kind=\"native\",config={pkg=\"fzf\"}},{kind=\"aur\",config={pkg=\"fzf\"}},"+
		"{kind=\"go\",config={pkg=\"github.com/junegunn/fzf\"}}]\n"+
		"candidate_order=[{kind=\"native\"},{kind=\"aur\"},{kind=\"go\"}]\n")

	irHash, _, err := SnapshotIntentMetadata(luaB0FzfIR())
	if err != nil {
		t.Fatal(err)
	}
	explicitHash, _, err := SnapshotIntentMetadata(explicit)
	if err != nil {
		t.Fatal(err)
	}
	legacyHash, _, err := SnapshotIntentMetadata(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if irHash["fzf"] != explicitHash["fzf"] {
		t.Fatalf("IR intent hash %s != explicit TOML hash %s", irHash["fzf"], explicitHash["fzf"])
	}
	if irHash["fzf"] == legacyHash["fzf"] {
		t.Fatal("explicit definition sequence must not reuse the legacy intent identity")
	}

	oldLock := lockForSchema(t, legacy)
	if err := ValidateFrozen(legacy, oldLock); err != nil {
		t.Fatalf("control: legacy schema must accept its own lock: %v", err)
	}
	if err := ValidateFrozen(luaB0FzfIR(), oldLock); err == nil ||
		!strings.Contains(err.Error(), "methods changed for tool") {
		t.Fatalf("old lock against IR err = %v, want methods-changed drift", err)
	}
	if err := ValidateFrozen(explicit, oldLock); err == nil {
		t.Fatal("old lock against explicit TOML must also be rejected")
	}
	newLock := lockForSchema(t, explicit)
	if err := ValidateFrozen(luaB0FzfIR(), newLock); err != nil {
		t.Fatalf("IR must accept a lock written for the explicit representation: %v", err)
	}
}

func TestLuaB0RecipeDigestDivergentFailsClosed(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	divergent := "sha256:" + strings.Repeat("b", 64)
	ir := &config.Schema{Version: 1, Tools: map[string]*config.Tool{
		"br": {
			Name:   "br",
			Recipe: &config.RecipeOrigin{Name: "br", Digest: digest},
			Methods: []*config.MethodCandidate{
				{Kind: "brew", Config: map[string]any{"pkg": "dicklesworthstone/tap/br"}},
			},
		},
	}}
	snapshot, err := SnapshotRecipeDigests(ir)
	if err != nil || snapshot["br"] != digest {
		t.Fatalf("digest snapshot = %v, %v", snapshot, err)
	}
	for _, tc := range []struct {
		name   string
		stored map[string]string
		wantOK bool
	}{
		{"matching digest", map[string]string{"br": digest}, true},
		{"divergent digest", map[string]string{"br": divergent}, false},
		{"missing digest", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock := &Lock{Version: CurrentVersion, RecipeDigest: tc.stored}
			err := ValidateRecipeDigests(ir, lock)
			if tc.wantOK && err != nil {
				t.Fatalf("matching digest rejected: %v", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatal("divergent or missing digest accepted")
			}
		})
	}
}

// Materializing an inferred native candidate (the simple-list form) as an
// explicit IR candidate preserves method, package and order, but it is an
// identity change: the intent hash marks both forms, so a lock written for
// one representation cannot be consumed by the other, and a pre-marker lock
// (kind/label only) matches neither.
func TestLuaB0InferredNativeIdentityDistinct(t *testing.T) {
	simple := luaB0Parse(t, "schema_version=1\n[tools]\nsimple=[\"fzf\"]\n")
	inferred := simple.Tools["fzf"].Methods[0]
	if !inferred.Inferred || inferred.Kind != "native" || inferred.Config["pkg"] != "fzf" {
		t.Fatalf("simple form = %+v, want inferred native fzf", inferred)
	}
	ir := &config.Schema{Version: 1, Tools: map[string]*config.Tool{
		"fzf": {Name: "fzf", Methods: []*config.MethodCandidate{
			{Kind: "native", Config: map[string]any{"pkg": "fzf"}},
		}},
	}}
	if ir.Tools["fzf"].Methods[0].Inferred {
		t.Fatal("IR candidate must be explicit")
	}
	simpleHash, _, err := SnapshotIntentMetadata(simple)
	if err != nil {
		t.Fatal(err)
	}
	irHash, _, err := SnapshotIntentMetadata(ir)
	if err != nil {
		t.Fatal(err)
	}
	if simpleHash["fzf"] == irHash["fzf"] {
		t.Fatal("inferred native and explicit native must not share an intent identity")
	}
	// Neither form keeps the pre-marker encoding (sha256 of kind, NUL,
	// label, NUL per candidate): a one-sided marker would leave a
	// pre-marker shorthand lock indistinguishable from explicit.
	legacy := sha256.Sum256([]byte("native\x00\x00"))
	legacyHash := hex.EncodeToString(legacy[:])
	if irHash["fzf"] == legacyHash || simpleHash["fzf"] == legacyHash {
		t.Fatal("pre-marker hash must match neither representation")
	}
	oldLock := &Lock{Version: 1, MethodsHash: map[string]string{"fzf": legacyHash}}
	if err := ValidateFrozen(ir, oldLock); err == nil {
		t.Fatal("pre-marker shorthand lock against explicit IR must be rejected")
	}
	if err := ValidateFrozen(simple, oldLock); err == nil {
		t.Fatal("pre-marker lock against shorthand schema must be rejected until update/repin")
	}
	simpleLock := lockForSchema(t, simple)
	if err := ValidateFrozen(simple, simpleLock); err != nil {
		t.Fatalf("control: shorthand schema must accept its own lock: %v", err)
	}
	if err := ValidateFrozen(ir, simpleLock); err == nil ||
		!strings.Contains(err.Error(), "methods changed for tool") {
		t.Fatalf("shorthand lock against explicit IR err = %v, want methods-changed drift", err)
	}
	irLock := lockForSchema(t, ir)
	if err := ValidateFrozen(simple, irLock); err == nil {
		t.Fatal("explicit lock against shorthand schema must also be rejected")
	}
}

// B0 no_strategy: frozen validation refuses a present empty closed order
// with the shared reason, standalone (no retained definition, previously
// skipped as virtual) and over a retained definition alike.
func TestLuaB0NoStrategyFrozenRefused(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"standalone", "schema_version=1\n[tools.probe]\ncandidate_order=[]\n"},
		{"retained", "schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}}]\ncandidate_order=[]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := luaB0Parse(t, tc.body)
			err := ValidateFrozen(schema, &Lock{Version: CurrentVersion})
			if err == nil || !strings.Contains(err.Error(), config.ReasonNoStrategy) {
				t.Fatalf("ValidateFrozen err = %v, want %s refusal", err, config.ReasonNoStrategy)
			}
		})
	}
}

// Frozen v1 refuses no_strategy with the same shared reason as v2; the
// legacy envelope must not resurrect the virtual-group reading.
func TestLuaB0NoStrategyFrozenV1Refused(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"standalone", "schema_version=1\n[tools.probe]\ncandidate_order=[]\n"},
		{"retained", "schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}}]\ncandidate_order=[]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := luaB0Parse(t, tc.body)
			err := ValidateFrozen(schema, &Lock{Version: 1})
			if err == nil || !strings.Contains(err.Error(), config.ReasonNoStrategy) {
				t.Fatalf("ValidateFrozen v1 err = %v, want %s refusal", err, config.ReasonNoStrategy)
			}
		})
	}
}
