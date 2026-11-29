package lock

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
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
	if err := ValidateFrozenForHost(schema, frozen, facts); err != nil {
		t.Fatalf("ValidateFrozenForHost() rejected a projection without the inapplicable tool: %v", err)
	}
	if err := ValidateFrozen(schema, frozen); err == nil {
		t.Fatal("strict ValidateFrozen() accepted a projection missing a tool")
	}
}
