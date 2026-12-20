package exec

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	depstate "github.com/Khorea1/depengine/internal/state"
)

// Decode into Facts as the legacy detector does, but run no detector or
// installer. This checks existing in-memory state behavior, not the Lua model.
func TestLegacyAndroidFactsPrerequisiteClaims(t *testing.T) {
	isAndroid := false
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"lf": {
			Name: "lf", Requires: []string{"nsxiv"},
			RequiresWhen: map[string]*config.Condition{
				"nsxiv": {
					TargetFamily: []string{"unix"}, DistroFamilyNot: []string{"openwrt"}, IsAndroid: &isAndroid,
				},
			},
		},
	}}
	report := &ExecReport{Tools: []ToolResult{{Tool: "lf", Status: StatusAlready}}}
	resource, err := plan.PrerequisiteResource("nsxiv")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, facts string
		want        []string
	}{
		{"explicit false", `{"target_family":"unix","distro_id":"debian","is_android":false}`, []string{"lf", "other"}},
		{"omitted", `{"target_family":"unix","distro_id":"debian"}`, []string{"lf", "other"}},
		{"null", `{"target_family":"unix","distro_id":"debian","is_android":null}`, []string{"lf", "other"}},
		{"true", `{"target_family":"unix","distro_id":"debian","is_android":true}`, []string{"other"}},
		{"unknown clan", `{"target_family":"unix"}`, []string{"other"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var facts platform.Facts
			if err := json.Unmarshal([]byte(tt.facts), &facts); err != nil {
				t.Fatal(err)
			}
			ex := &Executor{facts: &facts}
			current := &depstate.State{
				Tools: map[string]depstate.ToolState{"lf": {}, "nsxiv": {}},
				OwnedResources: []plan.OwnedResourceState{{
					Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"other"},
				}},
			}
			if err := ex.claimSchemaDependencyResources(current, schema, report); err != nil {
				t.Fatal(err)
			}
			if len(current.OwnedResources) != 1 {
				t.Fatalf("expected one tracked resource, got %+v", current.OwnedResources)
			}
			got := current.OwnedResources[0]
			if got.Resource != resource || got.Ownership != plan.OwnershipDepengine || !slices.Equal(got.Dependents, tt.want) {
				t.Fatalf("resource after claim: %+v, want unchanged identity and ownership, dependents %v", got, tt.want)
			}
		})
	}
}
