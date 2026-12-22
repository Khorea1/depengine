package app

import (
	"context"
	"fmt"
	"sort"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/graph"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func parseGraphView(value string) (graph.GraphView, error) {
	switch value {
	case "declared":
		return graph.DeclaredView, nil
	case "effective":
		return graph.EffectiveView, nil
	case "resolved":
		return graph.ResolvedView, nil
	default:
		return graph.DeclaredView, fmt.Errorf("unknown graph view %q (valid: declared, effective, resolved)", value)
	}
}

// graphSliceRequested reports whether the graph command must slice the typed
// IR. The default (dependency direction, unbounded depth) is the historical
// `--only` closure and keeps using schema-level filtering.
func graphSliceRequested(direction graph.Direction, depth int) bool {
	return direction != graph.DirectionDeps || depth != graph.Unbounded
}

// validateGraphSliceOptions rejects slicing flags that have no root to slice
// from, instead of silently ignoring them.
func validateGraphSliceOptions(only string, direction graph.Direction, depth int) error {
	if depth < graph.Unbounded {
		return fmt.Errorf("--depth must be >= 0, or %d for unbounded", graph.Unbounded)
	}
	if graphSliceRequested(direction, depth) && only == "" {
		return fmt.Errorf("--direction and --depth require --only")
	}
	return nil
}

// sliceDeclaredGraph builds the declared IR from the complete tool set and
// slices it around the --only root.
//
// --skip and --profile keep their existing meaning: they decide whether the
// root itself is eligible and never remove nodes reached by the traversal.
// ok is false when the root is missing or filtered out.
func sliceDeclaredGraph(tools map[string]*config.Tool, only, skip, profile string, direction graph.Direction, depth int) (sliced graph.Graph, ok bool, err error) {
	if len(filterTools(tools, only, skip, profile)) == 0 {
		return graph.Graph{}, false, nil
	}
	sliced, err = graph.BuildDeclaredGraph(tools).Slice([]string{only}, direction, depth)
	if err != nil {
		return graph.Graph{}, false, err
	}
	return sliced, true, nil
}

func validateGraphProjectionOptions(view graph.GraphView, includeInactive bool) error {
	if includeInactive && view == graph.DeclaredView {
		return fmt.Errorf("--show-inactive requires --view effective or --view resolved")
	}
	return nil
}

// graphCandidateResolver probes candidate selection for the named tools.
// It is a seam so tests can count probes instead of running real backends.
type graphCandidateResolver func(ctx context.Context, schema *config.Schema, facts *platform.Facts, candidateTools map[string]struct{}) (map[string]int, error)

// graphProjectionState carries candidate resolution across the two
// projections of one graph command: the scheduled slice that decides levels,
// then the display slice widened with optional relations. Probing is the
// expensive part (ExplainTool may query backends), so a tool is probed at
// most once per command, and the display projection never probes a tool that
// only entered through an optional relation — its method prerequisites stay
// unselected instead of widening the command's work to draw information.
type graphProjectionState struct {
	resolve   graphCandidateResolver
	selected  map[string]int
	resolved  map[string]struct{}
	scheduled map[string]struct{}
}

func newGraphProjectionState() *graphProjectionState {
	return &graphProjectionState{
		resolve:   resolvedGraphCandidates,
		selected:  make(map[string]int),
		resolved:  make(map[string]struct{}),
		scheduled: make(map[string]struct{}),
	}
}

func projectGraphView(ctx context.Context, declared graph.Graph, schema *config.Schema, facts *platform.Facts, view graph.GraphView, includeInactive bool) (graph.Graph, error) {
	return newGraphProjectionState().project(ctx, declared, schema, facts, view, includeInactive, false)
}

// project projects one slice. With restrictToScheduled, candidate probing is
// limited to tools of the first (scheduled) slice; other tools keep no
// selected candidate.
func (st *graphProjectionState) project(ctx context.Context, declared graph.Graph, schema *config.Schema, facts *platform.Facts, view graph.GraphView, includeInactive, restrictToScheduled bool) (graph.Graph, error) {
	if !restrictToScheduled {
		for id := range declared.Nodes {
			st.scheduled[id] = struct{}{}
		}
	}
	if view == graph.DeclaredView {
		return declared.Project(view, graph.ProjectionContext{IncludeInactive: includeInactive})
	}

	needsGuards, candidateTools := graphProjectionRequirements(declared, view)
	if !needsGuards && len(candidateTools) == 0 {
		return declared.Project(view, graph.ProjectionContext{IncludeInactive: includeInactive})
	}

	if facts == nil {
		return graph.Graph{}, fmt.Errorf("host facts are required for %s graph projection", view)
	}

	projection := graph.ProjectionContext{IncludeInactive: includeInactive}
	if needsGuards {
		projection.GuardActive = func(guard graph.Guard) (bool, error) {
			return matchGraphGuard(guard, facts)
		}
	}

	if len(candidateTools) > 0 {
		if err := st.resolveCandidates(ctx, schema, facts, candidateTools, restrictToScheduled); err != nil {
			return graph.Graph{}, fmt.Errorf("resolve graph candidates: %w", err)
		}
		selected := st.selected
		projection.SelectedCandidate = func(toolID string, candidate int) bool {
			selectedCandidate, ok := selected[toolID]
			return ok && selectedCandidate == candidate
		}
	}

	projected, err := declared.Project(view, projection)
	if err != nil {
		return graph.Graph{}, err
	}
	return projected, nil
}

func (st *graphProjectionState) resolveCandidates(ctx context.Context, schema *config.Schema, facts *platform.Facts, candidateTools map[string]struct{}, restrictToScheduled bool) error {
	pending := make(map[string]struct{})
	for name := range candidateTools {
		if _, done := st.resolved[name]; done {
			continue
		}
		if restrictToScheduled {
			if _, ok := st.scheduled[name]; !ok {
				continue
			}
		}
		pending[name] = struct{}{}
	}
	if len(pending) == 0 {
		return nil
	}
	selected, err := st.resolve(ctx, schema, facts, pending)
	if err != nil {
		return err
	}
	for name := range pending {
		st.resolved[name] = struct{}{}
	}
	for name, candidate := range selected {
		st.selected[name] = candidate
	}
	return nil
}

func graphProjectionRequirements(declared graph.Graph, view graph.GraphView) (bool, map[string]struct{}) {
	candidateTools := make(map[string]struct{})
	needsGuards := false
	for _, edge := range declared.Edges {
		if edge.Guard != nil {
			needsGuards = true
		}
		if view == graph.ResolvedView && edge.Kind == graph.MethodRequire {
			candidateTools[edge.To] = struct{}{}
		}
	}
	return needsGuards, candidateTools
}

func matchGraphGuard(guard graph.Guard, facts *platform.Facts) (bool, error) {
	condition, ok := guard.(*config.Condition)
	if !ok {
		return false, fmt.Errorf("unsupported graph guard %T", guard)
	}
	return condition.Match(facts), nil
}

func resolvedGraphCandidates(ctx context.Context, schema *config.Schema, facts *platform.Facts, candidateTools map[string]struct{}) (map[string]int, error) {
	selected := make(map[string]int)
	if schema == nil || len(candidateTools) == 0 {
		return selected, nil
	}

	clan := platform.ResolveFamily(facts)

	executor := newProjectExecutor(schema, clan, facts, run.OSExecRunner{})

	names := make([]string, 0, len(candidateTools))
	for name := range candidateTools {
		if schema.Tools[name] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate, ok := selectedGraphCandidate(executor.ExplainTool(ctx, schema.Tools[name], clan))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ok {
			selected[name] = candidate
		}
	}

	return selected, nil
}

func selectedGraphCandidate(attempts []exec.MethodAttempt) (int, bool) {
	attempt, ok := exec.FirstSelectableAttempt(attempts)
	if !ok {
		return 0, false
	}
	// A synthesized winning candidate has no declared ordinal. It is still
	// the selected plan, so stop here rather than incorrectly selecting a
	// later declared candidate and retaining its activation edges.
	if !attempt.CandidateKnown {
		return 0, false
	}
	return attempt.Candidate, true
}
