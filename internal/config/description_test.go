package config

import (
	"strings"
	"testing"
)

func TestDescriptionMetadataLayeringAndLiteralText(t *testing.T) {
	catalog, err := ParseRecipeBytes("demo.toml", []byte(`recipe_version = 1
[packages.demo]
description = "Catalog {id}"
[packages.demo.go]
pkg = "example.com/demo"
`), map[string]string{"id": "mint"})
	if err != nil {
		t.Fatal(err)
	}
	manifest := parseLayerForMerge(t, true, `[packages.demo]
description = "Personal description"`, nil)
	inherited := parseLayerForMerge(t, false, `[tools.demo]`, nil)
	cleared := parseLayerForMerge(t, false, `[tools.demo]
description = ""`, nil)
	overridden := parseLayerForMerge(t, false, `[tools.demo]
description = "Project description"`, nil)
	if got := catalog.Tools["demo"].Description; got != "Catalog {id}" {
		t.Fatalf("description expanded: %q", got)
	}
	if got := len(catalog.Tools["demo"].Methods); got != 1 {
		t.Fatalf("description became a method: %d", got)
	}
	for _, tt := range []struct {
		project *Schema
		want    string
	}{{inherited, "Personal description"}, {cleared, ""}, {overridden, "Project description"}} {
		merged := MergeLayersWithProvenance(catalog, manifest, tt.project)
		if got := merged.Tools["demo"].Description; got != tt.want {
			t.Fatalf("description = %q, want %q", got, tt.want)
		}
	}
	for _, value := range []string{`42`, `"bad\nline"`, `"bad\u001b"`} {
		raw := []byte("schema_version = 1\n[tools.demo]\ndescription = " + value)
		if _, err := ParseProjectSchemaBytes("schema.toml", raw, nil); err == nil || !strings.Contains(err.Error(), "description") {
			t.Fatalf("invalid description %s: %v", value, err)
		}
	}
}
