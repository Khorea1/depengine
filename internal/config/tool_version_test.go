package config

import (
	"strings"
	"testing"
)

func parseToolVersionTest(t *testing.T, body string) *Schema {
	t.Helper()
	s, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n"+body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestToolWideVersionProjectionIsImmutableAndPerMethodVersionsRemainLocal(t *testing.T) {
	s := parseToolVersionTest(t, `[tools.demo]
version = "1.2.3"
method_only = ["native", "npm"]
native = "demo"
npm = "demo"
`)
	tool := s.Tools["demo"]
	if len(tool.Methods) != 2 {
		t.Fatalf("methods=%+v", tool.Methods)
	}
	if _, err := Validate(s, []string{"native", "npm"}); err != nil {
		t.Fatal(err)
	}
	chosen := SelectMethods(tool, []string{"native", "npm"}, "apt")
	if len(chosen) != 2 || chosen[0].Kind != "native" || chosen[1].Kind != "npm" {
		t.Fatalf("selected methods=%+v", chosen)
	}
	if chosen[0].Config["version"] != nil {
		t.Fatalf("unsupported native acquired a version: %+v", chosen[0].Config)
	}
	if got := chosen[1].Config["version"]; got != "1.2.3" {
		t.Fatalf("npm version=%v, want 1.2.3", got)
	}
	if chosen[1].DeclaredCandidate == nil {
		t.Fatal("lost declared candidate identity")
	}
	for _, method := range tool.Methods {
		if _, found := method.Config["version"]; found {
			t.Fatalf("read-only projection mutated schema: %+v", method)
		}
	}

	// Historical behavior is deliberately unchanged without a tool-level
	// version, even when another candidate has a method-local version.
	legacy := parseToolVersionTest(t, `[tools.demo]
method_only = ["cargo", "npm"]
cargo = { pkg = "demo", version = "99.0.0" }
npm = "demo"
`)
	chosen = SelectMethods(legacy.Tools["demo"], []string{"cargo", "npm"}, "")
	if chosen[0].Config["version"] != "99.0.0" || chosen[1].Config["version"] != nil {
		t.Fatalf("method-local version unexpectedly became global: %+v", chosen)
	}
}

func TestToolWideVersionRejectsConflictAndImpossibleSelection(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"conflict", `[tools.demo]
version = "1.2.3"
cargo = { pkg = "demo", version = "2.0.0" }
`, "conflicts with tool-wide version"},
		{"unsupported-only", `[tools.demo]
version = "1.2.3"
native = "demo"
`, "requires at least one exact-version-capable method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := parseToolVersionTest(t, tc.body)
			_, err := Validate(s, []string{"cargo", "native"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate()=%v, want %q", err, tc.want)
			}
		})
	}
}

func TestToolWideVersionRespectsLayerPrecedence(t *testing.T) {
	lower := parseToolVersionTest(t, `[tools.demo]
version = "1.0.0"
npm = "demo"
`)
	upper := parseToolVersionTest(t, `[tools.demo]
version = "2.0.0"
`)
	merged := MergeLayers(lower, upper)
	if got := merged.Tools["demo"].Version; got != "2.0.0" {
		t.Fatalf("merged version=%q", got)
	}
	if got := SelectMethods(merged.Tools["demo"], []string{"npm"}, "")[0].Config["version"]; got != "2.0.0" {
		t.Fatalf("projected version=%v", got)
	}
	if got := SelectMethods(lower.Tools["demo"], []string{"npm"}, "")[0].Config["version"]; got != "1.0.0" {
		t.Fatalf("lower layer was mutated, version=%v", got)
	}
}

func TestToolWideVersionRejectsFloatingSelectorsBeforeResolution(t *testing.T) {
	for _, version := range []string{"latest", "stable", "1.x", "^1.2.3", "1.*", ">=1.2.3", "1.2 3", "{version}"} {
		_, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n[tools.demo]\nversion = \""+version+"\"\nnpm = \"demo\"\n"), nil)
		if err == nil || !strings.Contains(err.Error(), "must be an exact immutable version") {
			t.Errorf("version %q: got %v", version, err)
		}
	}
}
