package config

import (
	"os"
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/platform"
)

// Go baseline for the proposed Lua strategies list. Retaining a definition
// from the catalog and including it in the effective order are separate.
func TestBrCatalogCandidateClosedOrderBaseline(t *testing.T) {
	projectBytes, err := os.ReadFile("../../schema.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	project, err := ParseProjectSchemaBytes("schema.example.toml", projectBytes, nil)
	if err != nil {
		t.Fatal(err)
	}
	recipeBytes, err := os.ReadFile("../../recipes/br.toml")
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := ParseRecipeBytes("br.toml", recipeBytes, nil)
	if err != nil {
		t.Fatal(err)
	}

	kinds := func(candidates []*MethodCandidate) []string {
		out := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			out = append(out, candidate.Kind)
		}
		return out
	}
	facts := &platform.Facts{IsAndroid: new(false), OS: "linux", TargetFamily: "unix", TargetArch: "x86_64", Libc: "musl"}
	defaultOrder := []string{"github", "brew"}
	isolated := SelectMethods(project.Tools["br"], defaultOrder, "")
	if got := kinds(isolated); !slices.Equal(got, []string{"github"}) {
		t.Fatalf("isolated selection = %v, want [github]", got)
	}
	github, err := SpecializeDistribution(isolated[0], facts)
	if err != nil || github == nil || github.Config["asset"] != "br-{version}-{os_any}_musl_{arch_any}.tar.gz" {
		t.Fatalf("GitHub musl specialization = %+v, %v", github, err)
	}

	for _, tc := range []struct {
		name, order string
		want        []string
	}{
		{"legacy order", "", []string{"github", "brew"}},
		{"closed GitHub order", "candidate_order = [{kind = \"github\"}]", []string{"github"}},
		{"closed empty order", "candidate_order = []", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var override *Schema
			if tc.order != "" {
				override, err = ParseProjectSchemaBytes("order.toml",
					[]byte("schema_version = 1\n[tools.br]\n"+tc.order+"\n"), nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			merged := MergeLayers(recipe, project, override).Tools["br"]
			if merged == nil || len(merged.Methods) != 2 {
				t.Fatalf("merged definitions = %+v, want GitHub and Brew", merged)
			}
			brew := false
			for _, candidate := range merged.Methods {
				if candidate.Kind == "brew" && candidate.Config["pkg"] == "dicklesworthstone/tap/br" && candidate.When.Match(facts) {
					brew = true
				}
			}
			if !brew {
				t.Fatal("expected the applicable catalog Brew definition to remain")
			}
			selected := SelectMethods(merged, defaultOrder, "")
			if got := kinds(selected); !slices.Equal(got, tc.want) {
				t.Fatalf("selected order = %v, want %v", got, tc.want)
			}
		})
	}
}
