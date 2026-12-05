package app

import (
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/graph"
)

func TestGraphOptionalDiagnostics(t *testing.T) {
	tools := map[string]*config.Tool{
		"app":      {Requires: []string{"required"}, OptionalRequires: []string{"missing"}},
		"required": {},
	}
	g := graph.BuildDeclaredGraph(tools)
	levels, err := graph.SortGraph(g)
	if err != nil {
		t.Fatal(err)
	}
	g = graphWithOptionals(g, tools)
	formats := map[string]string{
		"text":    graph.RenderTextGraph(levels, g),
		"dot":     graph.RenderDOTGraph(g),
		"mermaid": graph.RenderMermaidGraph(g),
	}
	terminal, err := graph.RenderTerminalGraph(g, 120)
	if err != nil {
		t.Fatal(err)
	}
	formats["graph"] = terminal
	for format, output := range formats {
		if !strings.Contains(output, "optional not selected") || !strings.Contains(output, "missing") {
			t.Errorf("%s omitted optional diagnostic: %s", format, output)
		}
	}
	if _, err := graph.SortGraph(g); err != nil {
		t.Fatalf("optional edge constrained scheduling: %v", err)
	}
	if strings.Contains(graph.RenderTextGraph(levels, g), "level 0: missing") {
		t.Fatal("unselected dependency entered scheduling levels")
	}
}

func TestGraphOptionalDepthZero(t *testing.T) {
	tools := map[string]*config.Tool{"app": {OptionalRequires: []string{"missing"}}}
	g, err := graphWithOptionals(graph.BuildDeclaredGraph(tools), tools).Slice([]string{"app"}, graph.DirectionDeps, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(graph.RenderDOTGraph(g), "missing") {
		t.Fatal("depth zero included an optional dependency")
	}
}

func TestGraphOptionalSelected(t *testing.T) {
	s, err := config.ParseProjectSchemaBytes("schema.toml", []byte(`schema_version = 1
[defaults]
optional_dependencies = ["extra"]
[tools.app]
requires = ["base"]
optional_requires = ["extra"]
native = true
[tools.base]
native = true
[tools.extra]
native = true
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	g := graphWithOptionals(graph.BuildDeclaredGraph(s.Tools), s.Tools)
	output := graph.RenderDOTGraph(g)
	if !strings.Contains(output, `"extra" -> "app" [style=dashed,label="optional selected"]`) {
		t.Fatalf("selected optional edge missing: %s", output)
	}
	if !strings.Contains(output, `"base" -> "app";`) {
		t.Fatalf("mandatory edge lost: %s", output)
	}
}

func TestGraphOptionalSliceIncludesReachedRelations(t *testing.T) {
	schema := writeUpdateTestSchema(t, t.TempDir(), `schema_version = 1
[tools.app]
optional_requires = ["extra"]
native = true
[tools.extra]
requires = ["leaf"]
native = true
[tools.leaf]
native = true
`)
	for _, tc := range []struct {
		direction string
		root      string
		depth     string
		want      []string
		absent    []string
	}{
		{"deps", "app", "1", []string{"optional not selected"}, []string{"leaf"}},
		{"deps", "app", "2", []string{"optional not selected", "leaf", "required"}, nil},
		{"dependents", "leaf", "2", []string{"optional not selected", "leaf", "extra", "app"}, nil},
		{"both", "app", "2", []string{"optional not selected", "leaf", "required"}, nil},
	} {
		for _, format := range []string{"text", "dot", "mermaid", "graph"} {
			t.Run(tc.direction+"/"+tc.root+"/"+tc.depth+"/"+format, func(t *testing.T) {
				args := []string{"--schema", schema, "--no-manifest", "--no-catalog", "--only", tc.root, "--direction", tc.direction, "--depth", tc.depth, "--format", format}
				cmd := newGraphCmd()
				cmd.SetArgs(args)
				var err error
				out := captureStdout(t, func() { err = cmd.Execute() })
				if err != nil {
					t.Fatal(err)
				}
				for _, want := range tc.want {
					if !strings.Contains(out, want) {
						t.Errorf("missing %q in %s", want, out)
					}
				}
				for _, absent := range tc.absent {
					if strings.Contains(out, absent) {
						t.Errorf("unexpected %q in %s", absent, out)
					}
				}
			})
		}
	}
}

func TestGraphOptionalOnlyShowsUnselectedTargets(t *testing.T) {
	schema := writeUpdateTestSchema(t, t.TempDir(), `schema_version = 1
[defaults]
optional_dependencies = ["extra"]
[tools.app]
optional_requires = ["extra", "other", "missing"]
native = true
[tools.extra]
dependency_only = true
native = true
[tools.other]
dependency_only = true
native = true
`)
	for _, format := range []string{"text", "dot", "mermaid", "graph"} {
		t.Run(format, func(t *testing.T) {
			cmd := newGraphCmd()
			cmd.SetArgs([]string{"--schema", schema, "--no-manifest", "--no-catalog", "--only", "app", "--format", format})
			var err error
			out := captureStdout(t, func() { err = cmd.Execute() })
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"extra", "optional selected", "other", "missing", "optional not selected"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in %s", want, out)
				}
			}
		})
	}
}
