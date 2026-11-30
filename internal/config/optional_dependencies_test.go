package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/platform"
)

func optionalSchema(t *testing.T, body string) *Schema {
	t.Helper()
	s, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n"+body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOptionalDependenciesSelectionAndLayers(t *testing.T) {
	manifest := parseLayerForMerge(t, true, `[defaults]
optional_dependencies = ["extra", "required"]
[packages.app]
requires = ["required"]
optional_requires = ["extra", "required", "disabled"]`, nil)
	project := optionalSchema(t, `[tools.app]`)
	selected := MergeLayersWithProvenance(manifest, project)
	app := selected.Tools["app"]
	if got, want := app.GraphDependencies(), []string{"required", "extra"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selected = %v, want %v", got, want)
	}
	if got := app.Requires; !reflect.DeepEqual(got, []string{"required"}) {
		t.Fatalf("mandatory declaration was mutated: %v", got)
	}
	for _, body := range []string{
		"[defaults]\noptional_dependencies = []\n[tools.app]",
		"[tools.app]\noptional_requires = []",
	} {
		cleared := MergeLayers(manifest, optionalSchema(t, body))
		if got := cleared.Tools["app"].GraphDependencies(); !reflect.DeepEqual(got, []string{"required"}) {
			t.Fatalf("override %s: got %v", body, got)
		}
	}
	if got := manifest.Tools["app"].GraphDependencies(); !reflect.DeepEqual(got, []string{"required", "extra"}) {
		t.Fatalf("merge mutated input: %v", got)
	}
}

func TestOptionalDependenciesPlatformProjection(t *testing.T) {
	s := optionalSchema(t, `[defaults]
optional_dependencies = ["extra"]
[tools.app]
optional_requires = ["extra"]
requires_when = { extra = { os = ["windows"] } }
[tools.extra]
dependency_only = true
native = true`)
	app := s.Tools["app"]
	for _, os := range []string{"linux", "windows"} {
		facts := &platform.Facts{OS: os}
		want := 0
		if os == "windows" {
			want = 1
		}
		if got := len(app.EffectiveRequires(facts)); got != want {
			t.Fatalf("%s: effective count %d, want %d", os, got, want)
		}
		if got := len(FilteredTools(s.Tools, facts)["app"].GraphDependencies()); got != want {
			t.Fatalf("%s: projected count %d, want %d", os, got, want)
		}
	}
	if len(app.GraphDependencies()) != 1 {
		t.Fatal("host projection changed the original graph")
	}
}

func TestOptionalDependenciesCatalogClosure(t *testing.T) {
	root := t.TempDir()
	writeRecipe(t, root, "app", `[packages.app]
optional_requires = ["extra", "missing"]
native = true`)
	writeRecipe(t, root, "extra", `[packages.extra]
requires = ["leaf"]
native = true`)
	writeRecipe(t, root, "leaf", `[packages.leaf]
native = true`)
	catalog := NewCatalog([]string{root})
	for _, tc := range []struct {
		selection string
		count     int
		fails     bool
	}{
		{`[]`, 1, false},
		{`["extra"]`, 3, false},
		{`["missing"]`, 0, true},
	} {
		s := optionalSchema(t, "[defaults]\noptional_dependencies = "+tc.selection+"\n[tools.app]")
		res, err := ResolveLayers(s, nil, catalog, nil, true)
		if tc.fails {
			if err == nil || !strings.Contains(err.Error(), "missing") {
				t.Fatalf("selected missing recipe: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if res.CatalogCount != tc.count || len(res.Schema.Tools) != tc.count {
			t.Fatalf("%s: catalog count %d, tools %v", tc.selection, res.CatalogCount, res.Schema.Tools)
		}
		if tc.count == 3 {
			for _, dep := range []string{"extra", "leaf"} {
				if tool := res.Schema.Tools[dep]; tool == nil || !tool.DependencyOnly {
					t.Fatalf("catalog dependency %s: %+v", dep, tool)
				}
			}
		}
	}
}

func TestOptionalDependenciesStrictGrammar(t *testing.T) {
	for _, body := range []string{
		`[tools.app]
optional_requires = "extra"`,
		`[tools.app]
optional_requires = ["extra", "extra"]`,
		`[tools.app]
optional_requires = [""]`,
		`[tools.app]
optional_requires = ["{id}"]`,
		`[defaults]
optional_dependencies = ["{id}"]
[tools.app]`,
		`[defaults]
optional_dependencies = [42]
[tools.app]`,
		`[tools.app.native]
pkg = "app"
optional_requires = ["extra"]`,
	} {
		_, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n"+body), map[string]string{"id": "extra"})
		if err == nil || !strings.Contains(err.Error(), "optional_") {
			t.Errorf("invalid optional declaration accepted: %s: %v", body, err)
		}
	}
}

func TestOptionalSelectionPrecedenceAndDefaultsOnlyManifest(t *testing.T) {
	project := optionalSchema(t, `[defaults]
optional_dependencies = ["a"]
[tools.app]
optional_requires = ["a", "b"]
[tools.a]
dependency_only = true
native = true
[tools.b]
dependency_only = true
native = true`)
	manifest := parseLayerForMerge(t, true, `[defaults]
optional_dependencies = ["b", "unused-in-this-project"]`, nil)
	if len(manifest.Tools) != 0 {
		t.Fatal("expected defaults-only manifest")
	}
	for _, tc := range []struct {
		name      string
		selection *OptionalSelection
		want      []string
	}{
		{"inherit", nil, []string{"b"}},
		{"none", &OptionalSelection{Mode: OptionalNone}, nil},
		{"all", &OptionalSelection{Mode: OptionalAll}, []string{"a", "b"}},
		{"named", &OptionalSelection{Mode: OptionalSelected, Names: []string{"a"}}, []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ResolveLayersWithOptional(project, manifest, nil, nil, true, tc.selection)
			if err != nil {
				t.Fatal(err)
			}
			got := res.Schema.Tools["app"].GraphDependencies()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	empty := parseLayerForMerge(t, true, `[defaults]
optional_dependencies = []`, nil)
	res, err := ResolveLayers(project, empty, nil, nil, false)
	if err != nil || len(res.Schema.Tools["app"].GraphDependencies()) != 0 {
		t.Fatalf("explicit empty manifest: %v / %v", res, err)
	}
	_, err = ResolveLayersWithOptional(project, manifest, nil, nil, false, &OptionalSelection{Mode: OptionalSelected, Names: []string{"typo"}})
	if err == nil || !strings.Contains(err.Error(), "typo") {
		t.Fatalf("unknown CLI selector: %v", err)
	}
	if got := project.Tools["app"].GraphDependencies(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("mutated source: %v", got)
	}
}

func TestOptionalSelectionAllTransitiveCatalog(t *testing.T) {
	root := t.TempDir()
	writeRecipe(t, root, "app", `[packages.app]
optional_requires = ["extra"]
native = true`)
	writeRecipe(t, root, "extra", `[packages.extra]
optional_requires = ["leaf"]
native = true`)
	writeRecipe(t, root, "leaf", `[packages.leaf]
native = true`)
	project := optionalSchema(t, "[defaults]\noptional_dependencies = []\n[tools.app]")
	manifest := parseLayerForMerge(t, true, `[defaults]
optional_dependencies = ["*"]`, nil)
	res, err := ResolveLayers(project, manifest, NewCatalog([]string{root}), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.CatalogCount != 3 || !reflect.DeepEqual(res.Schema.Tools["extra"].GraphDependencies(), []string{"leaf"}) {
		t.Fatalf("transitive all: %+v", res)
	}
	res, err = ResolveLayersWithOptional(project, manifest, NewCatalog([]string{root}), nil, false, &OptionalSelection{Mode: OptionalNone})
	if err != nil || res.CatalogCount != 1 {
		t.Fatalf("CLI none: %+v, %v", res, err)
	}
}

func TestOptionalSelectionWildcardGrammar(t *testing.T) {
	s := optionalSchema(t, `[defaults]
optional_dependencies = ["*"]
[tools.app]
optional_requires = ["extra"]`)
	if got := s.Tools["app"].GraphDependencies(); !reflect.DeepEqual(got, []string{"extra"}) {
		t.Fatalf("all: %v", got)
	}
	for _, body := range []string{
		`[defaults]
optional_dependencies = ["*", "extra"]
[tools.app]`,
		`[tools.app]
optional_requires = ["*"]`,
	} {
		_, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n"+body), nil)
		if err == nil {
			t.Fatalf("invalid wildcard accepted: %s", body)
		}
	}
}
