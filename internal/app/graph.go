package app

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/graph"
	"github.com/Khorea1/depengine/internal/term"
	"github.com/spf13/cobra"
)

// newGraphCmd builds `depengine graph`.
func newGraphCmd() *cobra.Command {
	graphSchema := new(string)
	graphManifest := new(string)
	graphNoManifest := new(bool)
	graphFormat := new(string)
	graphWidth := new(int)
	graphView := new(string)
	graphShowInactive := new(bool)
	graphProfile := new(string)
	graphOnly := new(string)
	graphSkip := new(string)
	graphDirection := new(string)
	graphDepth := new(int)
	graphCatalog := new([]string)
	graphNoCatalog := new(bool)

	cmd := &cobra.Command{
		Use:   "graph",
		Short: ifPT("Mostrar o grafo de dependências", "Show the dependency graph"),
		Example: `  depengine graph --format mermaid
  depengine graph --format graph --width 100
  depengine graph --only nvim --direction dependents`,
		GroupID: groupInspect,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			catalog, err := catalogFromCommand(cmd)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runGraphView(cmd.Context(), graphViewOptions{
				schema:       graphSchema,
				manifest:     graphManifest,
				noManifest:   graphNoManifest,
				format:       graphFormat,
				width:        graphWidth,
				view:         graphView,
				showInactive: graphShowInactive,
				profile:      graphProfile,
				only:         graphOnly,
				skip:         graphSkip,
				direction:    graphDirection,
				depth:        graphDepth,
				catalog:      catalog,
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(graphSchema, "schema", defaultSchemaPath(), "path to schema.toml")
	f.StringVar(graphManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(graphNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	addCatalogFlags(cmd, graphCatalog, graphNoCatalog)
	addOptionalFlags(cmd)
	f.StringVar(graphFormat, "format", "text", "output format: mermaid, dot, text, graph")
	f.IntVar(graphWidth, "width", 0, "terminal width for --format graph (0 = detect terminal width)")
	f.StringVar(graphView, "view", "declared", "graph projection: declared, effective, resolved")
	f.BoolVar(graphShowInactive, "show-inactive", false, "include guard-inactive edges in effective/resolved views")
	f.StringVar(graphProfile, "profile", "", "only show tools with any matching tag; comma-separated tags are unioned")
	f.StringVar(graphOnly, "only", "", "only show subgraph for specific tool")
	f.StringVar(graphSkip, "skip", "", "skip specific tools (comma-separated)")
	f.StringVar(graphDirection, "direction", graph.DirectionDeps.String(), "with --only: traversal direction: deps, dependents, both")
	f.IntVar(graphDepth, "depth", graph.Unbounded, "with --only: maximum traversal depth in edges (-1 = unbounded, 0 = only the tool itself)")
	return cmd
}

// graphViewOptions is the resolved flag surface for `depengine graph`.
type graphViewOptions struct {
	schema       *string
	manifest     *string
	noManifest   *bool
	format       *string
	width        *int
	view         *string
	showInactive *bool
	profile      *string
	only         *string
	skip         *string
	direction    *string
	depth        *int
	catalog      *config.Catalog
}

func runGraphView(ctx context.Context, opts graphViewOptions) error {
	switch *opts.format {
	case "mermaid", "dot", "text", "graph":
	default:
		fmt.Fprintf(os.Stderr, "error: unknown format %q (valid: mermaid, dot, text, graph)\n", *opts.format)
		return exitWithCode(2)
	}
	if *opts.format == "graph" && *opts.width < 0 {
		fmt.Fprintln(os.Stderr, "error: --width must not be negative (0 = detect terminal width)")
		return exitWithCode(2)
	}

	view, err := parseGraphView(*opts.view)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}
	if err := validateGraphProjectionOptions(view, *opts.showInactive); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}

	direction, err := graph.ParseDirection(*opts.direction)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}
	if err := validateGraphSliceOptions(*opts.only, direction, *opts.depth); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}

	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}
	project, err := loadProject(*opts.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: manifestPath, ManifestAuto: manifestAuto, Catalog: opts.catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("graph", err, false)
	}
	project.presentWarnings("")
	*opts.schema = project.SchemaPath
	s := project.Schema
	allTools := s.Tools
	if project.ManifestCount > 0 && project.ManifestAuto {
		fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", project.ManifestPath, project.ManifestCount)
	}
	if project.CatalogCount > 0 {
		fmt.Fprintf(os.Stderr, "  catalog: %s (%s)\n", strings.Join(project.CatalogRoots, string(os.PathListSeparator)), catalogCountText(project.CatalogCount))
	}
	// The historical `--only` closure keeps its schema-level filtering. Any
	// other direction or depth slices the complete typed IR instead, because
	// dependent traversal needs successor information that a pre-filtered
	// schema no longer has. s.Tools stays complete in that case so resolved
	// candidate selection can still see every tool it may probe.
	var declaredGraph graph.Graph
	if graphSliceRequested(direction, *opts.depth) {
		var ok bool
		declaredGraph, ok, err = sliceDeclaredGraph(s.Tools, *opts.only, *opts.skip, *opts.profile, direction, *opts.depth)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitWithCode(2)
		}
		if !ok {
			fmt.Fprintln(os.Stderr, "no tools matching filters")
			return nil
		}
	} else {
		s.Tools = filterTools(s.Tools, *opts.only, *opts.skip, *opts.profile)
		if len(s.Tools) == 0 {
			fmt.Fprintln(os.Stderr, "no tools matching filters")
			return nil
		}
		declaredGraph = graph.BuildDeclaredGraph(s.Tools)
	}
	projection := newGraphProjectionState()
	visibleGraph, err := projection.project(ctx, declaredGraph, s, project.Facts, view, *opts.showInactive, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: project %s graph: %v\n", view, err)
		return exitWithCode(3)
	}
	levels, err := graph.SortGraph(visibleGraph)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}
	if graphSliceRequested(direction, *opts.depth) {
		display := graphWithOptionals(graph.BuildDeclaredGraph(allTools), allTools)
		display, err = display.Slice([]string{*opts.only}, direction, *opts.depth)
		if err == nil {
			display, err = projection.project(ctx, display, s, project.Facts, view, *opts.showInactive, true)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: project %s graph: %v\n", view, err)
			return exitWithCode(3)
		}
		for i := range display.Edges {
			edge := &display.Edges[i]
			_, fromScheduled := visibleGraph.Nodes[edge.From]
			_, toScheduled := visibleGraph.Nodes[edge.To]
			if !fromScheduled || !toScheduled {
				edge.Role = graph.Activation
			}
		}
		visibleGraph = display
	} else {
		visibleGraph = graphWithOptionals(visibleGraph, allTools)
	}

	if *opts.format == "text" {
		// Text format is the human-facing one — give it a header naming the
		// working set, so a long level list doesn't start mid-air. Mermaid and
		// dot are machine-consumed; no decoration there.
		c := newCLIStyle(os.Stderr)
		_, _ = fmt.Fprintf(c.w, "%s\n\n", c.dim(fmt.Sprintf("%d tools in %d levels", len(visibleGraph.Nodes), len(levels))))
	}
	switch *opts.format {
	case "mermaid":
		fmt.Print(graph.RenderMermaidGraph(visibleGraph))
	case "dot":
		fmt.Print(graph.RenderDOTGraph(visibleGraph))
	case "text":
		fmt.Print(graph.RenderTextGraph(levels, visibleGraph))
	case "graph":
		// Unlike text, the terminal diagram carries its own structure, so it
		// gets no stderr header: everything the renderer outputs belongs to
		// the picture.
		width := *opts.width
		if width == 0 {
			width = term.OutputWidth()
		}
		out, err := graph.RenderTerminalGraph(visibleGraph, width)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitWithCode(2)
		}
		fmt.Print(out)
	}
	return nil
}

func graphWithOptionals(g graph.Graph, tools map[string]*config.Tool) graph.Graph {
	for i := range g.Edges {
		edge := &g.Edges[i]
		if edge.Kind == graph.ToolRequire && tools[edge.To] != nil && !slices.Contains(tools[edge.To].Requires, edge.From) && slices.Contains(tools[edge.To].OptionalRequires, edge.From) {
			edge.Optional = "optional selected"
		}
	}
	names := make([]string, 0, len(g.Nodes))
	for name := range g.Nodes {
		names = append(names, name)
	}
	for _, name := range names {
		tool := tools[name]
		if tool == nil {
			continue
		}
		for _, dependency := range tool.OptionalRequires {
			if slices.Contains(tool.GraphDependencies(), dependency) {
				continue
			}
			if _, ok := g.Nodes[dependency]; !ok {
				g.AddNode(graph.Node{ID: dependency})
			}
			g.AddEdge(graph.Edge{From: dependency, To: name, Kind: graph.ToolRequire, Role: graph.Activation, Optional: "optional not selected"})
		}
	}
	return g.Canonicalize()
}
