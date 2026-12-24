package config_test

import (
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/validate"
)

// B0 policy substitution (dep-1a5): a closed candidate order declared
// above the catalog substitutes the recipe's inherited legacy policy
// (method_only) instead of combining into a combination validation
// rejects. The substitution stays visible in provenance: MethodOnly is
// recorded with the substituting layer as source and the catalog as
// overridden, never silently dropped.
func TestShfmtCatalogCandidatePolicySubstitution(t *testing.T) {
	for _, tc := range []struct {
		name, order string
		catalog     bool
		want        []string
		substituted bool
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
			if tc.catalog && resolved.CatalogCount != 1 {
				t.Fatalf("recipe count = %d, want 1", resolved.CatalogCount)
			}
			if tc.substituted {
				if len(tool.MethodOnly) != 0 {
					t.Fatalf("inherited method_only survived substitution: %v", tool.MethodOnly)
				}
				var entry *config.FieldSource
				for i := range resolved.Schema.Provenance["shfmt"] {
					if resolved.Schema.Provenance["shfmt"][i].Field == "MethodOnly" {
						entry = &resolved.Schema.Provenance["shfmt"][i]
					}
				}
				if entry == nil || entry.Source != config.LayerSchema ||
					!slices.Contains(entry.Overridden, config.LayerCatalog) {
					t.Fatalf("MethodOnly provenance = %+v, want source schema overriding catalog", entry)
				}
			} else if tc.catalog && !slices.Equal(tool.MethodOnly, []string{"native", "aur", "go"}) {
				t.Fatalf("catalog policy = %v, want inherited method_only kept", tool.MethodOnly)
			}
			if result := validate.ValidateSchema(resolved.Schema, methodkind.KnownKinds()); result.HasErrors() {
				t.Fatalf("unexpected validation errors: %v", result.Errors)
			}
		})
	}
}
