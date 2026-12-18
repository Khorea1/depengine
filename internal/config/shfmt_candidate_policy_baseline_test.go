package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/validate"
)

// Current Go baseline, not the desired Lua contract: selection can be closed
// while inherited legacy policy still makes the resolved schema invalid.
// A Lua bridge must reconcile that policy after lowering. No Lua execution.
func TestShfmtCatalogCandidatePolicyBaseline(t *testing.T) {
	for _, tc := range []struct {
		name, order string
		catalog     bool
		want        []string
		conflict    bool
	}{
		{"isolated closed", "candidate_order = [{kind=\"go\"}]", false, []string{"go"}, false},
		{"catalog legacy order", "", true, []string{"native", "aur", "go"}, false},
		{"catalog closed", "candidate_order = [{kind=\"go\"}]", true, []string{"go"}, true},
		{"catalog closed empty", "candidate_order = []", true, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, err := config.ParseProjectSchemaBytes("shfmt.toml", []byte(
				"schema_version=1\n[tools.shfmt]\n"+
					"candidates=[{kind=\"go\", config={pkg=\"mvdan.cc/sh/v3/cmd/shfmt\"}}]\n"+
					tc.order+"\n"), nil)
			if err != nil {
				t.Fatal(err)
			}
			var catalog *config.Catalog
			if tc.catalog {
				catalog = config.NewCatalog([]string{"../../recipes"})
			}
			resolved, err := config.ResolveLayersWithOptional(project, nil, catalog, nil, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			tool := resolved.Schema.Tools["shfmt"]
			var got []string
			for _, candidate := range config.SelectMethods(tool, []string{"native", "aur", "go"}, "native") {
				got = append(got, candidate.Kind)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("selection = %v, want %v", got, tc.want)
			}
			if tc.catalog && (!slices.Equal(tool.MethodOnly, []string{"native", "aur", "go"}) || resolved.CatalogCount != 1) {
				t.Fatalf("catalog policy = %v, recipe count = %d", tool.MethodOnly, resolved.CatalogCount)
			}
			result := validate.ValidateSchema(resolved.Schema, methodkind.KnownKinds())
			if tc.conflict {
				if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "candidate_order conflicts with method_only or method_prefer") {
					t.Fatalf("validation errors = %v, want exactly the inherited policy conflict", result.Errors)
				}
			} else if result.HasErrors() {
				t.Fatalf("unexpected validation errors: %v", result.Errors)
			}
		})
	}
}
