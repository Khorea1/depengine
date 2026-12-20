package lock

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/platform"
)

// A v2 projection omits tools whose every method is excluded on the host. With
// facts, frozen validation must accept that lock; without facts it still
// demands whole-schema coverage.
func TestValidateFrozenForHostIgnoresInapplicableTools(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/portable.tar.gz"},
		}}},
		"foreign": {Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http",
			Config: map[string]any{
				"url": "https://example.test/foreign.tar.gz",
			},
			When: &config.Condition{OS: []string{"plan9"}},
		}}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")

	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err != nil {
		t.Fatalf("ValidateFrozenForHost() rejected a projection without the inapplicable tool: %v", err)
	}
	if err := ValidateFrozen(schema, frozen); err == nil {
		t.Fatal("strict ValidateFrozen() accepted a projection missing a tool")
	}
}

func TestFrozenDistributionCoverageDependsOnHost(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
		"foreign": {Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{{When: &config.Condition{OS: []string{"windows"}}}},
		}}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")
	linux := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, linux, newHostSelector(schema, linux)); err != nil {
		t.Fatalf("missing pin for an excluded distribution: %v", err)
	}
	windows := &platform.Facts{DistroID: "windows", OS: "windows", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, windows, newHostSelector(schema, windows)); err == nil {
		t.Fatal("accepted a missing pin on a matching host")
	}
}

func TestValidateFrozenForHostRejectsUncoveredCandidates(t *testing.T) {
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	for _, tc := range []struct {
		name string
		tool *config.Tool
	}{
		{"applicable", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "foreign"}}}}},
		{"unmatched method_only", &config.Tool{Name: "foreign", MethodOnly: []string{"go"}, Methods: []*config.MethodCandidate{{Kind: "cargo"}}}},
		{"ambiguous distributions", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{
				{When: &config.Condition{OS: []string{"linux"}}},
				{When: &config.Condition{Arch: []string{"x86_64"}}},
			},
		}}}},
		{"no matching distribution but applicable fallback", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{{When: &config.Condition{OS: []string{"windows"}}}},
		}, {Kind: "cargo", Config: map[string]any{"pkg": "foreign"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
				"foreign":  tc.tool,
			}}
			frozen := frozenV2TestLock(t, schema, "portable")
			if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err == nil {
				t.Fatal("frozen validation accepted an uncovered or invalid tool")
			}
		})
	}
}

func TestValidateFrozenForHostSelectsNativeAlias(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
		"foreign": {Name: "foreign", MethodOnly: []string{"apt"}, Methods: []*config.MethodCandidate{
			{Kind: "native", When: &config.Condition{DistroFamily: []string{"arch"}}},
			{Kind: "http", Config: map[string]any{"url": "https://example.test/foreign"}},
		}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err != nil {
		t.Fatalf("native alias did not select the inapplicable candidate: %v", err)
	}
}

func newHostSelector(schema *config.Schema, facts *platform.Facts) ToolCoverageSelector {
	e := exec.New()
	exec.WithFacts(facts)(e)
	exec.WithDefaultMethodOrder(schema.Defaults.MethodOrder)(e)
	return e
}

func TestValidateFrozenForHostRequiresSelectorWhenFactsPresent(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{}}
	frozen := frozenV2TestLock(t, schema)
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, nil); err == nil {
		t.Fatal("host-scoped validation accepted a nil coverage selector")
	}
}
