package config

import (
	"fmt"
	"maps"

	"github.com/Khorea1/depengine/internal/hostcond"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/platform"
)

// fieldPresence records declaration metadata used only while layering.
type fieldPresence map[string]bool

// Schema is the fully-normalized in-memory form of schema.toml after parsing.
type Schema struct {
	Version       int
	Defaults      Defaults
	Tools         map[string]*Tool
	AllowNewTools bool                     `json:"-"`
	Provenance    map[string][]FieldSource `json:"-"`
	// layer names the provenance layer this schema was resolved as. It is
	// transient merge metadata set by ResolveLayers so provenance can name the
	// real layer instead of guessing from position.
	layer string
	// ProjectRoot is the absolute directory containing the project schema.
	// It is runtime-only metadata used to resolve project-relative inputs such
	// as vendored/local artifacts; it is never serialized into plans or state.
	ProjectRoot string `json:"-"`
	// LockedRevision is transient lockfile state applied after schema parsing.
	// It preserves a requested mutable Git branch/tag in Config while forcing
	// Git-backed plan resolution (git, cargo --git) to reuse the immutable
	// commit recorded in depengine.lock.
	LockedRevision string `json:"-"`

	// defaultsPresence records fields explicitly declared in [defaults]. It is
	// runtime-only merge metadata so explicit zero/empty values can override
	// lower layers without leaking into state/lock serialization.
	defaultsPresence fieldPresence
}

// Defaults mirrors the [defaults] table. Omitted fields keep engine-safe
// defaults baked into the parser.
type Defaults struct {
	Manager     string
	AurHelper   string
	MethodOrder []string
	// OptionalDependencies opts in to optional tool requirements by name.
	OptionalDependencies []string `json:",omitempty"`
	// ArchMap/OSMap override the built-in {arch}/{os} spelling table for
	// every method unless the method declares its own map.
	ArchMap map[string]string
	OSMap   map[string]string
}

// DefaultBuckets maps ecosystem names to lists of method kinds.
var DefaultBuckets = methodkind.DefaultBuckets

// Tool is one entry under [tools].
type Tool struct {
	Name string `merge:"overwrite"`
	// Description is literal, human-facing metadata, not installation intent.
	Description string `merge:"overwrite" json:"-"`
	// Version is an exact, tool-wide version obligation. Unlike a method-local
	// version, it may never be weakened when choosing another method.
	Version          string                `merge:"overwrite"`
	PreInstall       []Hook                `merge:"overwrite"`
	PostInstall      []Hook                `merge:"overwrite"`
	RequiresWhen     map[string]*Condition `merge:"map"`
	Requires         []string              `merge:"overwrite"`
	OptionalRequires []string              `merge:"overwrite" json:",omitempty"`
	Methods          []*MethodCandidate    `merge:"methods"`
	MethodPrefer     []string              `merge:"overwrite"`
	MethodOnly       []string              `merge:"overwrite"`
	IsSimple         bool                  `merge:"overwrite"`
	Tags             []string              `merge:"union"`
	DependencyOnly   bool                  `merge:"overwrite"`

	// enabledOptionalRequires is derived from the merged defaults, never merged itself.
	enabledOptionalRequires []string
	closedCandidates        []candidateIdentity
	hasClosedCandidates     bool

	// Recipe is the catalog recipe that supplied this tool: winning root,
	// canonical file path and content digest. It is transient metadata: never
	// serialized into schema output, plans or state. Layer merge keeps the value
	// cloned from the catalog (lowest) layer.
	Recipe *RecipeOrigin `merge:"overwrite" json:"-"`

	// presence records fields explicitly declared by this layer. It keeps
	// layering semantics distinct from Go zero values (false, "", [] and {}).
	presence fieldPresence
}

// HasClosedCandidateOrder reports whether explicit candidate ordering is active.
func (t *Tool) HasClosedCandidateOrder() bool {
	return t.hasClosedCandidates
}

// ReasonNoStrategy is the shared consumer reason for a tool that declares
// no strategy: a present but empty closed candidate order (the Lua v0
// strategies = {} lowering). It lives in config so every consumer layer
// (exec, lock, app) names the same reason without an import cycle.
const ReasonNoStrategy = "no_strategy"

// DeclaresNoStrategy reports whether the tool deliberately closes its
// selection with zero candidates. Presence is the point: a tool with no
// methods and no closed order is a virtual dependency group, while a
// present empty order is a declaration that nothing may install this
// tool, whether or not lower-layer definitions are retained beneath it.
func (t *Tool) DeclaresNoStrategy() bool {
	return t != nil && t.hasClosedCandidates && len(t.closedCandidates) == 0
}

// RecipeOrigin identifies the catalog recipe a tool was resolved from. Root is
// the catalog root directory, RootIndex its position in the ordered root list
// (the first root containing the name wins), Path the canonical recipe file and
// Digest its canonical content digest.
type RecipeOrigin struct {
	Name      string
	Root      string
	RootIndex int
	Path      string
	Digest    string
}

// Hook is an explicitly tokenized command. Run[0] is the executable and the
// remaining elements are passed unchanged as argv.
type Hook struct {
	Run  []string
	When *Condition
}

// FilteredTools clones tools with Requires reduced to the dependencies that
// apply under facts. Tools without gated dependencies are reused.
func FilteredTools(tools map[string]*Tool, facts *platform.Facts) map[string]*Tool {
	if tools == nil || facts == nil {
		return tools
	}
	out := make(map[string]*Tool, len(tools))
	for name, tool := range tools {
		if len(tool.RequiresWhen) == 0 {
			out[name] = tool
			continue
		}
		clone := cloneTool(tool)
		clone.Requires = matchingRequires(tool.Requires, tool.RequiresWhen, facts)
		clone.enabledOptionalRequires = matchingRequires(tool.enabledOptionalRequires, tool.RequiresWhen, facts)
		out[name] = clone
	}
	return out
}

// EffectiveRequires returns dependencies whose conditions match facts. Nil
// facts disable filtering.
func (t *Tool) EffectiveRequires(facts *platform.Facts) []string {
	requires := t.GraphDependencies()
	if facts == nil || len(t.RequiresWhen) == 0 {
		return requires
	}
	return matchingRequires(requires, t.RequiresWhen, facts)
}

// ExecutableTools returns the tools that can execute on this host: every
// non-dependency-only root plus everything reachable from a root through an
// effective (facts-matching) requires edge or a declared method prerequisite.
// A dependency_only tool reachable only through an edge the facts disable
// never executes, so lock coverage must not demand a candidate for it; the
// execution closure already excludes it by the same effective-edge rule.
// Method prerequisites are followed for every declared method, matching the
// declared closure filterTools builds, because which method runs is a
// selection outcome rather than a target fact.
func ExecutableTools(tools map[string]*Tool, facts *platform.Facts) map[string]*Tool {
	out := make(map[string]*Tool, len(tools))
	queue := make([]string, 0, len(tools))
	for name, tool := range tools {
		if tool != nil && !tool.DependencyOnly {
			queue = append(queue, name)
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, exists := out[name]; exists {
			continue
		}
		tool, exists := tools[name]
		if !exists || tool == nil {
			continue
		}
		out[name] = tool
		queue = append(queue, tool.EffectiveRequires(facts)...)
		for _, method := range tool.Methods {
			if method != nil {
				queue = append(queue, method.Requires...)
			}
		}
	}
	return out
}

func matchingRequires(requires []string, guards map[string]*Condition, facts *platform.Facts) []string {
	out := make([]string, 0, len(requires))
	for _, dependency := range requires {
		if condition, gated := guards[dependency]; gated && !condition.Match(facts) {
			continue
		}
		out = append(out, dependency)
	}
	return out
}

func cloneTool(tool *Tool) *Tool {
	if tool == nil {
		return nil
	}
	out := *tool
	out.presence = maps.Clone(tool.presence)
	if tool.Recipe != nil {
		recipe := *tool.Recipe
		out.Recipe = &recipe
	}
	out.PreInstall = cloneHooks(tool.PreInstall)
	out.PostInstall = cloneHooks(tool.PostInstall)
	out.Requires = append([]string(nil), tool.Requires...)
	out.OptionalRequires = append([]string(nil), tool.OptionalRequires...)
	out.enabledOptionalRequires = append([]string(nil), tool.enabledOptionalRequires...)
	if tool.RequiresWhen != nil {
		out.RequiresWhen = make(map[string]*Condition, len(tool.RequiresWhen))
		for dependency, condition := range tool.RequiresWhen {
			if condition == nil {
				out.RequiresWhen[dependency] = nil
				continue
			}
			out.RequiresWhen[dependency] = hostcond.Clone(condition)
		}
	}
	out.Tags = append([]string(nil), tool.Tags...)
	out.MethodPrefer = append([]string(nil), tool.MethodPrefer...)
	out.MethodOnly = append([]string(nil), tool.MethodOnly...)
	out.closedCandidates = append([]candidateIdentity(nil), tool.closedCandidates...)
	out.Methods = cloneMethods(tool.Methods)
	return &out
}

func cloneHooks(hooks []Hook) []Hook {
	if hooks == nil {
		return nil
	}
	out := make([]Hook, len(hooks))
	for i, hook := range hooks {
		out[i] = hook
		out[i].Run = append([]string(nil), hook.Run...)
		if hook.When != nil {
			out[i].When = hostcond.Clone(hook.When)
		}
	}
	return out
}

func cloneMethods(methods []*MethodCandidate) []*MethodCandidate {
	if methods == nil {
		return nil
	}
	out := make([]*MethodCandidate, len(methods))
	for i, method := range methods {
		out[i] = cloneMethod(method)
	}
	return out
}

func cloneMethod(method *MethodCandidate) *MethodCandidate {
	if method == nil {
		return nil
	}
	out := *method
	out.presence = maps.Clone(method.presence)
	out.Requires = append([]string(nil), method.Requires...)
	out.PreInstall = cloneHooks(method.PreInstall)
	out.PostInstall = cloneHooks(method.PostInstall)
	out.Sources = cloneSources(method.Sources)
	out.Distributions = cloneDistributions(method.Distributions)
	out.ArchMap = maps.Clone(method.ArchMap)
	out.OSMap = maps.Clone(method.OSMap)
	if method.SecretRef != nil {
		secretRef := *method.SecretRef
		out.SecretRef = &secretRef
	}
	if method.ChecksumSecretRef != nil {
		secretRef := *method.ChecksumSecretRef
		out.ChecksumSecretRef = &secretRef
	}
	if method.SignatureSecretRef != nil {
		secretRef := *method.SignatureSecretRef
		out.SignatureSecretRef = &secretRef
	}
	out.Config = cloneAnyMap(method.Config)
	if method.When != nil {
		out.When = hostcond.Clone(method.When)
	}
	out.SelectedDistributionWhen = hostcond.Clone(method.SelectedDistributionWhen)
	return &out
}

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneAny(v)
	}
	return out
}

func cloneAny(v any) any {
	switch value := v.(type) {
	case map[string]any:
		return cloneAnyMap(value)
	case map[string]string:
		return maps.Clone(value)
	case []any:
		out := make([]any, len(value))
		for i := range value {
			out[i] = cloneAny(value[i])
		}
		return out
	case []string:
		return append([]string(nil), value...)
	default:
		return value
	}
}

func cloneSources(sources []Source) []Source {
	out := append([]Source(nil), sources...)
	for i := range out {
		if out[i].SecretRef != nil {
			ref := *out[i].SecretRef
			out[i].SecretRef = &ref
		}
	}
	return out
}

// cloneDistributions deep-copies distribution overrides including their
// conditions and entrypoint maps.
func cloneDistributions(in []Distribution) []Distribution {
	if in == nil {
		return nil
	}
	out := make([]Distribution, len(in))
	for i, d := range in {
		out[i] = d
		if d.When != nil {
			out[i].When = hostcond.Clone(d.When)
		}
		out[i].Entrypoints = maps.Clone(d.Entrypoints)
	}
	return out
}

// AssetSelector identifies one file inside a release: either the existing
// literal template (placeholders such as {version}, {arch_any}, {os_any})
// or an explicit regex. Exactly one form may be set; both empty means the
// distribution inherits the base asset.
type AssetSelector struct {
	Template string
	Regex    string
}

// Distribution is one host-compatible packaging of a method that needs it
// (see docs/specs/github-distributions.md). A distribution never creates
// another method and never changes method, origin, or install cycle: it only
// narrows artifact selection/materialization fields for matching hosts.
// Every scalar override uses an explicit Has flag so "absent" (inherit base)
// stays distinct from a zero value; Entrypoints uses nil for absent and
// replaces the whole map when present (no deep merge).
type Distribution struct {
	When                  *Condition
	Asset                 AssetSelector
	HasAsset              bool
	Checksum              string
	HasChecksum           bool
	ChecksumURL           string
	HasChecksumURL        bool
	ChecksumFileFormat    string
	HasChecksumFileFormat bool
	SignatureURL          string
	HasSignatureURL       bool
	Binary                string
	HasBinary             bool
	ExtractTo             string
	HasExtractTo          bool
	StripComponents       int64
	HasStripComponents    bool
	Entrypoints           map[string]string
}

// MethodCandidate is one way to install the parent Tool.
type MethodCandidate struct {
	Kind             string
	Label            string
	replaceCandidate bool
	Inferred         bool // synthesized by depengine rather than explicitly declared
	// DeclaredCandidate connects an effective versioned copy to its schema
	// candidate, preserving ordinal diagnostics without changing the schema.
	DeclaredCandidate *MethodCandidate `json:"-"`
	// ProjectRoot is inherited from the final project schema after layering.
	// Adapters may use it for project-relative resources, but must never persist
	// the machine-specific absolute value.
	ProjectRoot string `json:"-"`
	// LockedRevision is transient lockfile state applied after schema parsing.
	// It preserves a requested mutable Git branch/tag in Config while forcing
	// Git-backed plan resolution (git, cargo --git) to reuse the immutable
	// commit recorded in depengine.lock.
	LockedRevision string `json:"-"`
	// LockedDigest is the equivalent transient pin for mutable container tags.
	// Config keeps the requested tag for intent/drift reporting while container
	// planning, observation, execution, and removal use this immutable digest.
	LockedDigest string `json:"-"`
	// LockedVersion is a concrete ecosystem package version applied from the
	// lock while Config keeps its original mutable version request.
	LockedVersion string `json:"-"`
	// TargetArch and TargetOS carry raw host facts used by runtime artifact
	// matching. They are transient execution metadata, not schema Config keys.
	TargetArch string `json:"-"`
	TargetOS   string `json:"-"`
	// ResolvedVersion and ResolvedChecksum carry concrete runtime resolution
	// results without smuggling phase state through the user-authored Config map.
	ResolvedVersion  string `json:"-"`
	ResolvedChecksum string `json:"-"`
	// RebootRequired and OwnsArchivePayload are transient execution outcomes.
	RebootRequired     bool `json:"-"`
	OwnsArchivePayload bool `json:"-"`
	When               *Condition
	// SelectedDistributionWhen preserves the selected distribution condition separately
	// from method-level When for downstream runtime policy checks. It is transient
	// selection metadata and is never serialized or stored in Config.
	SelectedDistributionWhen *Condition `json:"-"`
	Config                   map[string]any
	Err                      error
	ArchMap                  map[string]string
	OSMap                    map[string]string
	Requires                 []string
	Sources                  []Source
	// Distributions holds optional per-host payload variants for methods
	// whose upstream publishes different artifacts per platform (see
	// docs/specs/github-distributions.md). Nil means no specialization.
	Distributions []Distribution
	// PreInstall/PostInstall are candidate-local lifecycle hooks. Tool-level
	// hooks remain supported as generic hooks that are projected onto every
	// selected candidate.
	PreInstall         []Hook
	PostInstall        []Hook
	SecretRef          *SecretReference
	ChecksumSecretRef  *SecretReference
	SignatureSecretRef *SecretReference

	// presence records typed metadata explicitly supplied by this layer.
	// Config already preserves key presence directly.
	presence fieldPresence
}

// Source is repository configuration scoped to a single method candidate.
type Source struct {
	Kind      string
	Name      string
	URL       string
	Revision  string
	SecretRef *SecretReference
}

// SecretReference names external secret material without storing its value.
type SecretReference struct {
	Provider string
	Name     string
}

// GraphDependencies returns mandatory and opted-in optional requirements,
// before platform conditions are evaluated. Mandatory requirements win.
func (t *Tool) GraphDependencies() []string {
	if len(t.enabledOptionalRequires) == 0 {
		return t.Requires
	}
	out := make([]string, 0, len(t.Requires)+len(t.enabledOptionalRequires))
	out = append(out, t.Requires...)
	return append(out, t.enabledOptionalRequires...)
}

// WithGraphDependencies returns a graph-only copy with exactly the supplied
// edges, preventing derived optional edges from reappearing after filtering.
func (t *Tool) WithGraphDependencies(dependencies []string) *Tool {
	out := *t
	out.Requires = append([]string(nil), dependencies...)
	out.enabledOptionalRequires = nil
	return &out
}

// selectOptionalDependencies recomputes the effective edges from declarations
// after parsing or merging. Never mutate the mandatory Requires list.
func selectOptionalDependencies(tools map[string]*Tool, selected []string) {
	enabled := make(map[string]bool, len(selected))
	for _, name := range selected {
		enabled[name] = true
	}
	for _, tool := range tools {
		tool.enabledOptionalRequires = nil
		if len(enabled) == 0 || len(tool.OptionalRequires) == 0 {
			continue
		}
		seen := make(map[string]bool, len(tool.Requires)+len(tool.OptionalRequires))
		for _, name := range tool.Requires {
			seen[name] = true
		}
		for _, name := range tool.OptionalRequires {
			if (enabled["*"] || enabled[name]) && !seen[name] {
				tool.enabledOptionalRequires = append(tool.enabledOptionalRequires, name)
				seen[name] = true
			}
		}
	}
}

func (t *Tool) GraphTags() []string { return t.Tags }

func (t *Tool) GraphDependencyOnly() bool { return t.DependencyOnly }

// GraphWalkDependencies exposes tool-level requirements and their declared
// conditions without importing the graph package into config.
func (t *Tool) GraphWalkDependencies(yield func(dependency string, guard fmt.Stringer)) {
	for _, dependency := range t.GraphDependencies() {
		var guard fmt.Stringer
		if condition := t.RequiresWhen[dependency]; condition != nil {
			guard = condition
		}
		yield(dependency, guard)
	}
}

// GraphWalkMethodDependencies exposes each method candidate independently so
// graph construction does not lose guards or collapse candidates sharing a
// method kind.
func (t *Tool) GraphWalkMethodDependencies(yield func(candidate int, method string, dependencies []string, guard fmt.Stringer)) {
	for candidateIndex, candidate := range t.Methods {
		if candidate == nil {
			continue
		}
		method := candidate.Kind
		if candidate.Label != "" {
			method = candidate.Label
		}
		var guard fmt.Stringer
		if candidate.When != nil {
			guard = candidate.When
		}
		yield(candidateIndex, method, candidate.Requires, guard)
	}
}

func (t *Tool) GraphConditionalDependencies() map[string][]string {
	dependencies := make(map[string][]string)
	t.GraphWalkMethodDependencies(func(_ int, method string, requires []string, _ fmt.Stringer) {
		dependencies[method] = append(dependencies[method], requires...)
	})
	return dependencies
}
