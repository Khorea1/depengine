package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/hostcond"
	"github.com/Khorea1/depengine/internal/methodkind"

	"github.com/Khorea1/depengine/internal/log"
	"github.com/pelletier/go-toml/v2"
)

// MergeStrategy defines how a field is merged across layers.
type MergeStrategy int

const (
	MergeOverwrite  MergeStrategy = iota // most specific wins entirely
	MergeMapMerge                        // key-by-key within map, most specific wins per key
	MergeUnionSlice                      // union without duplicates
	MergeLocalOnly                       // only schema layer may set; manifest presence is error
	MergeMethods                         // special: merge method slices by Kind, then MapMerge Config
)

// MethodConfigFieldStrategy defines merge policy per Config key of MethodCandidate.
var MethodConfigFieldStrategy = map[string]MergeStrategy{
	"pkg":           MergeOverwrite,
	"pkg_overrides": MergeMapMerge,
	"url":           MergeOverwrite,
	"build":         MergeOverwrite,
	"checksum":      MergeOverwrite,
	"checksum_url":  MergeOverwrite,
	"extract_to":    MergeOverwrite,
	"install_dir":   MergeOverwrite,
	"git":           MergeOverwrite,
	"binary":        MergeOverwrite,
}

// Provenance layer names. The project schema has the highest precedence, the
// personal manifest sits above the catalog, and the catalog is the lowest
// declarative layer. CombinedSource marks a field whose effective value is the
// merge of every declaring layer rather than the value of a single layer.
const (
	LayerSchema    = "schema"
	LayerManifest  = "manifest"
	LayerCatalog   = "catalog"
	CombinedSource = "both"
)

// FieldSource describes which layer contributed to a field's value. Source is
// the effective origin at the point this entry was recorded; because entries
// accumulate across merges, the last entry for a field carries the final
// origin. Values keeps the value every declaring layer contributed and
// Overridden lists declared layers whose value the effective value replaced.
type FieldSource struct {
	Field      string         `json:"field"`
	Source     string         `json:"source"` // "schema", "manifest", "catalog" or "both"
	Schema     any            `json:"schema,omitempty"`
	Manifest   any            `json:"manifest,omitempty"`
	Merged     any            `json:"merged"`
	Values     map[string]any `json:"values,omitempty"`
	Overridden []string       `json:"overridden,omitempty"`
}

// provenanceCollector accumulates FieldSource entries during a merge.
type provenanceCollector struct {
	toolName string
	sources  []FieldSource
}

func (pc *provenanceCollector) record(field, source string, schemaVal, manifestVal, mergedVal any, values map[string]any, overridden []string) {
	if pc == nil {
		return
	}
	pc.sources = append(pc.sources, FieldSource{
		Field:      field,
		Source:     source,
		Schema:     schemaVal,
		Manifest:   manifestVal,
		Merged:     mergedVal,
		Values:     values,
		Overridden: overridden,
	})
}

// mergeConfig holds options for MergeLayers.
type mergeConfig struct {
	collectProvenance bool
}

// ErrorCode is a stable identifier for a class of validation or schema error.
// This duplicates internal/validate.ErrorCode to avoid an import cycle.
type ErrorCode string

// ParseSchemaError is returned when a project schema or manifest is invalid
// (invalid TOML, validation errors, redeclared tools, etc.),
// as opposed to an I/O or runtime error. Callers use errors.As to distinguish
// schema errors (exit code 2) from runtime errors (exit code 3).
type ParseSchemaError struct {
	Err error
}

func (e *ParseSchemaError) Error() string { return e.Err.Error() }
func (e *ParseSchemaError) Unwrap() error { return e.Err }

// SchemaCodeError is a typed error carrying a stable ErrorCode, used when the
// schema has a well-defined validation problem (e.g. duplicate tool declaration).
// Callers can use errors.As to extract the code programmatically.
type SchemaCodeError struct {
	Code ErrorCode
	Path string
	Line int
	Msg  string
}

func (e *SchemaCodeError) Error() string {
	return fmt.Sprintf("%s:%d: [%s] %s", e.Path, e.Line, e.Code, e.Msg)
}

// ParseProjectSchema loads and normalizes a project TOML or Lua schema.
func ParseProjectSchema(path string, m map[string]string) (*Schema, error) {
	return parseDocument(path, m, "tools", "schema_version", false)
}

// ParseManifest loads and normalizes a personal TOML or Lua manifest.
func ParseManifest(path string, m map[string]string) (*Schema, error) {
	return parseDocument(path, m, "packages", "schema_version", false)
}

// ParseManifestBytes parses an already-read personal manifest.
func ParseManifestBytes(path string, raw []byte, m map[string]string) (*Schema, error) {
	return parseDocumentBytes(path, raw, m, "packages", "schema_version", false)
}

// ParseRecipeBytes loads and normalizes a single-recipe catalog file from
// already-read bytes, used by catalog lookup so the file is read once for both
// parsing and content identity. A recipe uses the manifest grammar (one entry
// under [packages]) with recipe_version instead of schema_version, and must
// contain exactly one package. The package name is validated against the file
// name by Catalog.Lookup.
func ParseRecipeBytes(path string, raw []byte, m map[string]string) (*Schema, error) {
	return parseDocumentBytes(path, raw, m, "packages", "recipe_version", true)
}

// ParseProjectSchemaBytes is ParseProjectSchema over already-read bytes. It
// lets an embedded project-schema fragment (for example the self-update
// recipe) go through the same strict parser as a file without requiring a
// temporary checkout.
func ParseProjectSchemaBytes(path string, raw []byte, m map[string]string) (*Schema, error) {
	return parseDocumentBytes(path, raw, m, "tools", "schema_version", false)
}

// parseDocument loads, decodes and normalizes a depengine declaration. It produces a
// flat Schema where the three declaration shapes (simple list, inline table,
// full [tools.X] block) all collapse into Tool + MethodCandidate pairs. The
// substitution map m is applied to every string leaf during normalization:
// this is where {arch}/{distro_family}/{os}/{kernel}/{libc}/{init_system}/...
// get replaced. Pass nil for m to skip placeholder expansion (use for
// read-only operations like check/validate).
//
// Behavior notes:
//   - placeholder expansion runs AFTER TOML decoding and BEFORE ordering,
//     so method_order, when.distro_family and every internal/url/build field get
//     the same treatment uniformly, except literal tool descriptions.
//   - placeholders unknown to m are left untouched; validation layer is
//     responsible for flagging them, not the parser.
//   - the `simple` list is processed first; an inline table redeclaring a
//     simple tool is an error (SchemaCodeError with Code "E_DUPE_TOOL").
func parseDocument(path string, m map[string]string, sectionName, versionField string, recipe bool) (*Schema, error) {
	rawBytes, err := ReadDeclaration(path)
	if err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("reading schema %s: %w", path, err)}
	}
	return parseDocumentBytes(path, rawBytes, m, sectionName, versionField, recipe)
}

func parseDocumentBytes(path string, rawBytes []byte, m map[string]string, sectionName, versionField string, recipe bool) (*Schema, error) {
	if m == nil {
		m = map[string]string{}
	}

	var raw map[string]any
	var roles map[string]luaRole
	diagnostic := func(err error) error { return enrichSchemaError(err, rawBytes) }
	if filepath.Ext(path) == ".lua" {
		var err error
		raw, roles, err = luaDocument(rawBytes, sectionName, versionField, recipe)
		if err != nil {
			return nil, &ParseSchemaError{Err: fmt.Errorf("parse Lua %s: %w", path, err)}
		}
		diagnostic = luaDiagnostic
	} else if err := toml.Unmarshal(rawBytes, &raw); err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("parse TOML %s: %w", path, err)}
	}

	// Order selectors must be literal before any host fact is substituted:
	// expanding a placeholder there would make the candidate sequence depend
	// on the parsing host (ADR-007).
	if err := validateOrderSelectorsBeforeExpansion(raw, sectionName); err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("%s: %w", path, diagnostic(err))}
	}

	if err := validateOptionalNamesBeforeExpansion(raw, sectionName); err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("%s: %w", path, diagnostic(err))}
	}

	// {arch}/{os} are deliberately withheld from this first, whole-tree
	// expansion pass and resolved afterwards, once per method (see the
	// arch_map/os_map resolution loop below): arch_map/os_map layering
	// (method > [defaults] > engine builtin) picks the *effective*
	// spelling before {arch}/{os} gets substituted, and that choice can
	// differ per method, so it can't be folded into this single global
	// map. Every other placeholder is expanded here exactly as before.
	// hasArch/hasOS false means m carries no facts at all (validate/check-
	// style callers pass nil or {}), in which case {arch}/{os} are left
	// untouched below too, exactly like the pre-existing behavior for
	// every other unknown-to-m placeholder.
	rawArch, hasArch := m["arch"]
	rawOS, hasOS := m["os"]
	mWithoutArchOS := make(map[string]string, len(m))
	for k, v := range m {
		if k == "arch" || k == "os" {
			continue
		}
		mWithoutArchOS[k] = v
	}
	expanded := ExpandAll(raw, mWithoutArchOS).(map[string]any)
	// Descriptions are literal metadata, not host-dependent templates.
	if tools, ok := raw[sectionName].(map[string]any); ok {
		expandedTools := expanded[sectionName].(map[string]any)
		for name, entry := range tools {
			if tool, ok := entry.(map[string]any); ok {
				if description, declared := tool["description"]; declared {
					expandedTools[name].(map[string]any)["description"] = description
				}
			}
		}
	}
	raw = expanded

	if err := validateRawSchema(raw, sectionName, versionField, recipe); err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("%s: %w", path, diagnostic(err))}
	}

	// Extract rawTools from the specified section.
	rawTools, _ := raw[sectionName].(map[string]any)
	if rawTools == nil {
		rawTools = map[string]any{}
	}

	defaults, defaultsPresence := extractDefaultsWithPresence(raw["defaults"])

	tools, err := normalizeTools(path, rawTools, defaults)
	if err != nil {
		return nil, &ParseSchemaError{Err: err}
	}

	for name, role := range roles {
		tools[name].luaRole = role
		if role == luaStrategies {
			// Presence clears both parts of an inherited legacy policy during merge.
			tools[name].presence["MethodOnly"] = true
			tools[name].presence["MethodPrefer"] = true
		}
	}
	allowNewTools := false
	if sectionName == "packages" && !recipe {
		if manifestRaw, ok := raw["manifest"]; ok {
			if manifestMap, ok := manifestRaw.(map[string]any); ok {
				if allow, ok := manifestMap["allow_new_tools"]; ok {
					allowNewTools, _ = allow.(bool)
				}
			}
		}
	}

	// {arch}/{os} were withheld above; now that arch_map/os_map layering is
	// known (defaults parsed, tools/methods built with their own ArchMap/
	// OSMap hoisted out), resolve them per-recipient:
	//
	//   - "github" method candidates keep raw arch/os matching metadata and
	//     The adapter needs the machine's raw arch/os facts (uname-style
	//     "x86_64", GOOS-style "linux"/"darwin"/...) to resolve
	//     {arch_any}/{os_any} against the real release-asset list at
	//     install time — those two tokens are adapter-owned and were never
	//     in m's key set to begin with, so Expand always left them
	//     untouched. Adapters have no other way to reach platform.Facts, so
	//     we stash the two raw values it needs directly on its own method
	//     candidates here. github does its own arch/os resolution via
	//     regex over every known synonym (ghrelease.archSynonyms/
	//     osSynonyms). Keep these raw matching facts separate from native
	//     {arch}/{os} substitutions: every eligible config field below still
	//     expands through its effective method > defaults > builtin alias.
	//     {arch_any}/{os_any} are absent from that expansion map and remain
	//     literal for adapter-side matching.
	//   - tool hooks: command arguments, not
	//     part of any method's Config, so arch_map/os_map (scoped to
	//     [defaults] and method blocks) doesn't apply to them — they just
	//     get the raw fact value, same as every other placeholder.
	//   - every other method candidate's Config: {arch}/{os} resolve
	//     through resolveAlias's method > defaults > builtin layering
	//     before substitution.
	if hasArch || hasOS {
		backfill := map[string]string{}
		if hasArch {
			backfill["arch"] = rawArch
		}
		if hasOS {
			backfill["os"] = rawOS
		}
		for _, tool := range tools {
			expandHooks(tool.PreInstall, backfill)
			for _, method := range tool.Methods {
				expandHooks(method.PreInstall, backfill)
				expandHooks(method.PostInstall, backfill)
			}
			expandHooks(tool.PostInstall, backfill)
		}
	}

	for _, tool := range tools {
		for _, mc := range tool.Methods {
			if _, hasRepo := mc.Config["repo"]; hasRepo {
				mc.TargetArch = m["arch"]
				mc.TargetOS = m["os"]
			}
			if !hasArch && !hasOS {
				continue
			}
			localMap := map[string]string{}
			if hasArch {
				localMap["arch"] = resolveAlias(rawArch, mc.ArchMap, defaults.ArchMap, defaultArchMap)
			}
			if hasOS {
				localMap["os"] = resolveAlias(rawOS, mc.OSMap, defaults.OSMap, defaultOSMap)
			}
			mc.Config = ExpandAll(mc.Config, localMap).(map[string]any)
			// Distribution overrides carry the same placeholders as Config
			// ({arch}/{os} resolve per method here; every other placeholder
			// was already expanded in the whole-tree pass). Regex bodies get
			// the same treatment: bare {arch}/{os} expand now, while
			// {arch_any}/{os_any}/{version} stay literal for match time.
			for i := range mc.Distributions {
				expandDistributionPlaceholders(&mc.Distributions[i], localMap)
			}
		}
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, &ParseSchemaError{Err: fmt.Errorf("resolve schema path %s: %w", path, err)}
	}
	if recipe && len(tools) != 1 {
		return nil, &ParseSchemaError{Err: fmt.Errorf("%s: a recipe must declare exactly one package, got %d", path, len(tools))}
	}

	projectRoot := filepath.Dir(absPath)
	bindProjectRoot(tools, projectRoot)
	selectOptionalDependencies(tools, defaults.OptionalDependencies)

	return &Schema{Version: 1, Defaults: defaults, Tools: tools, AllowNewTools: allowNewTools, ProjectRoot: projectRoot, defaultsPresence: defaultsPresence}, nil
}

func bindProjectRoot(tools map[string]*Tool, projectRoot string) {
	for _, tool := range tools {
		for _, method := range tool.Methods {
			if method != nil {
				method.ProjectRoot = projectRoot
			}
		}
	}
}

// DefaultMethodOrder is the engine-wide canonical preference order for
// install methods. This is delegated to methodkind.DefaultMethodOrder — the
// single source of truth.
var DefaultMethodOrder = methodkind.DefaultMethodOrder

func extractDefaults(raw any) Defaults {
	d, _ := extractDefaultsWithPresence(raw)
	return d
}

func extractDefaultsWithPresence(raw any) (Defaults, fieldPresence) {
	d := Defaults{
		Manager:     "native",
		AurHelper:   "paru",
		MethodOrder: append([]string(nil), DefaultMethodOrder...),
	}
	presence := fieldPresence{}
	if raw == nil {
		return d, presence
	}
	rm, ok := raw.(map[string]any)
	if !ok {
		return d, presence
	}
	if _, ok := rm["manager"]; ok {
		presence["Manager"] = true
	}
	if v, ok := rm["manager"].(string); ok && v != "" {
		d.Manager = v
	}
	if _, ok := rm["aur_helper"]; ok {
		presence["AurHelper"] = true
	}
	if v, ok := rm["aur_helper"].(string); ok && v != "" {
		d.AurHelper = v
	}
	if v, ok := rm["optional_dependencies"]; ok {
		presence["OptionalDependencies"] = true
		d.OptionalDependencies = toStringSlice(v)
	}
	if v, ok := rm["arch_map"]; ok {
		presence["ArchMap"] = true
		d.ArchMap = normalizeAliasMap(v)
	}
	if v, ok := rm["os_map"]; ok {
		presence["OSMap"] = true
		d.OSMap = normalizeAliasMap(v)
	}
	rawOrder, hasOrder := rm["method_prefer"]
	fieldName := "method_prefer"
	if !hasOrder {
		rawOrder, hasOrder = rm["method_order"] // compatibility alias; method_prefer is canonical
		fieldName = "method_order"
	}
	if hasOrder {
		presence["MethodOrder"] = true
		if v, ok := rawOrder.([]any); ok {
			order := make([]string, 0, len(v))
			for _, item := range v {
				if str, ok := item.(string); ok {
					order = append(order, str)
				} else {
					log.Default.Debug("extractDefaults: ignoring non-string method preference item", "field", fieldName, "value", item)
				}
			}
			// Defaults method_prefer is a priority prefix. An explicitly empty
			// prefix therefore resets a lower-layer preference to engine order.
			seen := make(map[string]bool, len(order))
			merged := make([]string, 0, len(DefaultMethodOrder))
			merged = append(merged, order...)
			for _, k := range order {
				seen[k] = true
			}
			for _, k := range DefaultMethodOrder {
				if !seen[k] {
					merged = append(merged, k)
				}
			}
			d.MethodOrder = merged
		}
	}
	return d, presence
}

func normalizeTools(path string, rawTools map[string]any, defaults Defaults) (map[string]*Tool, error) {
	tools := map[string]*Tool{}

	if err := addSimpleTools(tools, rawTools, path, defaults); err != nil {
		return nil, err
	}

	// Sort named tools to keep duplicate-declaration diagnostics deterministic.
	for _, name := range sortedKeys(rawTools, "simple") {
		if _, dup := tools[name]; dup {
			line, _ := findLineInFile(path, name)
			return nil, &SchemaCodeError{
				Code: "E_DUPE_TOOL",
				Path: path,
				Line: line,
				Msg:  fmt.Sprintf("tool %q redeclared (simple + inline table)", name),
			}
		}
		tool, err := parseToolDecl(path, name, rawTools[name], defaults)
		if err != nil {
			return nil, err
		}
		tools[name] = tool
	}
	return tools, nil
}

func addSimpleTools(tools map[string]*Tool, rawTools map[string]any, path string, defaults Defaults) error {
	if sim, ok := rawTools["simple"].([]any); ok {
		for _, item := range sim {
			name, ok := item.(string)
			if !ok {
				continue
			}
			if _, dup := tools[name]; dup {
				line, _ := findLineInFile(path, name)
				return &SchemaCodeError{
					Code: "E_DUPE_TOOL",
					Path: path,
					Line: line,
					Msg:  fmt.Sprintf("tool %q redeclared (simple list)", name),
				}
			}
			tools[name] = &Tool{
				Name:     name,
				IsSimple: true,
				presence: fieldPresence{"Name": true, "IsSimple": true},
				Methods: []*MethodCandidate{{
					Kind:     defaults.Manager,
					Inferred: true,
					Config:   map[string]any{"pkg": name},
					presence: fieldPresence{"Inferred": true},
				}},
			}
		}
	}

	return nil
}

func parseToolDecl(path, name string, val any, defaults Defaults) (*Tool, error) {
	tool := &Tool{Name: name, presence: fieldPresence{"Name": true, "IsSimple": true}}
	valMap, ok := val.(map[string]any)
	if !ok {
		line, _ := findLineInFile(path, name)
		return nil, fmt.Errorf("%s:%d: tool %q: expected inline table, got %T", path, line, name, val)
	}

	if _, ok := valMap["description"]; ok {
		tool.presence["Description"] = true
	}
	tool.Description, _ = valMap["description"].(string)
	if _, ok := valMap["version"]; ok {
		tool.presence["Version"] = true
	}
	tool.Version, _ = valMap["version"].(string)
	if _, ok := valMap["requires"]; ok {
		tool.presence["Requires"] = true
	}
	if r, ok := valMap["requires"].([]any); ok {
		tool.Requires = anySliceToStrings(r)
		if len(tool.Requires) == 0 {
			tool.Requires = nil
		}
	}
	if v, ok := valMap["optional_requires"]; ok {
		tool.presence["OptionalRequires"] = true
		tool.OptionalRequires = toStringSlice(v)
	}
	if _, ok := valMap["dependency_only"]; ok {
		tool.presence["DependencyOnly"] = true
	}
	tool.DependencyOnly, _ = valMap["dependency_only"].(bool)
	// requires_when gates individual deps by platform facts:
	// `requires_when = { fontconfig = { target_family = ["unix"] } }`.
	if _, ok := valMap["requires_when"]; ok {
		tool.presence["RequiresWhen"] = true
	}
	if rw, ok := valMap["requires_when"].(map[string]any); ok {
		tool.RequiresWhen = make(map[string]*Condition, len(rw))
		for dep, v := range rw {
			wm, ok := v.(map[string]any)
			if !ok {
				line, _ := findLineInFile(path, name)
				return nil, fmt.Errorf("%s:%d: tool %q: requires_when.%s: expected inline table, got %T", path, line, name, dep, v)
			}
			tool.RequiresWhen[dep] = parseCondition(wm)
		}
	}
	if _, ok := valMap["pre_install"]; ok {
		tool.presence["PreInstall"] = true
	}
	if _, ok := valMap["post_install"]; ok {
		tool.presence["PostInstall"] = true
	}
	tool.PreInstall = parseHooks(valMap["pre_install"])
	tool.PostInstall = parseHooks(valMap["post_install"])
	if _, ok := valMap["tags"]; ok {
		tool.presence["Tags"] = true
	}
	if t, ok := valMap["tags"].([]any); ok {
		tool.Tags = anySliceToStrings(t)
	}

	expandMethodBuckets(valMap)

	// Read per-tool method preference keys. The per-tool `method_order`
	// alias (deprecated spelling of method_prefer) has been removed; a
	// schema still using it now gets its value treated like any other
	// unrecognized key — see buildMethods/Validate for the resulting
	// diagnostics.
	if _, ok := valMap["method_prefer"]; ok {
		tool.presence["MethodPrefer"] = true
	}
	if mp, ok := valMap["method_prefer"].([]any); ok {
		tool.MethodPrefer = anySliceToStrings(mp)
	}
	if _, ok := valMap["method_only"]; ok {
		tool.presence["MethodOnly"] = true
	}
	if mo, ok := valMap["method_only"].([]any); ok {
		tool.MethodOnly = anySliceToStrings(mo)
	}

	if raw, ok := valMap["candidates"]; ok {
		tool.Methods = parseExplicitCandidates(raw)
	} else {
		tool.Methods = OrderMethods(buildMethods(name, valMap), defaults.MethodOrder)
	}
	if raw, ok := valMap["candidate_order"]; ok {
		tool.closedCandidates = parseClosedCandidates(raw)
		tool.hasClosedCandidates = true
	}
	return tool, nil
}

func expandMethodBuckets(valMap map[string]any) {
	// Expand bucket names into their corresponding method kinds.
	// Ex: `ruff = { python = true }` → `ruff = { pipx = true, uv = true }`
	// Supports three shapes:
	//   bool:   python = true       → each method gets true
	//   string: python = "pkgname"  → each method gets the package name
	//   map:    python = { pkg = …, when = … } → each method gets a clone of the config
	for k, v := range valMap {
		methods, ok := DefaultBuckets[k]
		if !ok {
			continue
		}
		switch tv := v.(type) {
		case bool:
			if !tv {
				continue
			}
			setBucketMethods(valMap, methods, true)
		case string:
			setBucketMethods(valMap, methods, tv)
		case map[string]any:
			for _, m := range methods {
				if _, exists := valMap[m]; !exists {
					valMap[m] = maps.Clone(tv)
				}
			}
		default:
			continue
		}
		delete(valMap, k)
	}
}

func setBucketMethods(valMap map[string]any, methods []string, value any) {
	for _, m := range methods {
		if _, exists := valMap[m]; !exists {
			valMap[m] = value
		}
	}
}

// platformMethodConditions maps method kinds that are inherently bound to
// a single OS/distro family to their implicit when condition. Applied
// during parseMethod when the user hasn't set an explicit when.
var platformMethodConditions = buildPlatformMethodConditions()

func buildPlatformMethodConditions() map[string]Condition {
	out := make(map[string]Condition)
	for _, contract := range methodkind.Contracts {
		if len(contract.ImplicitDistroFamily) > 0 {
			condition := Condition{DistroFamily: append([]string(nil), contract.ImplicitDistroFamily...)}
			out[contract.Kind] = condition
			for _, alias := range contract.Aliases {
				out[alias] = condition
			}
		}
	}
	return out
}

func parseMethod(kind string, val any) (*MethodCandidate, error) {
	mc := &MethodCandidate{Kind: kind, Config: map[string]any{}, presence: fieldPresence{}}

	switch t := val.(type) {
	case string:
		// inline scalar: `apt = "fd-find"` → pkg
		mc.Config["pkg"] = t
	case bool:
		if t {
			// true → usa tool.Name como pkg (SubstitutePkg fallback)
			mc.Config["pkg"] = ""
		} else {
			return nil, fmt.Errorf("method %q: invalid value false (use true, a package name, or a config table)", kind)
		}
	case map[string]any:
		// `when` and `kind` are hoisted out; everything else stays in Config.
		if rawWhen, ok := t["when"]; ok {
			mc.presence["When"] = true
			mc.When = parseCondition(rawWhen)
			delete(t, "when")
		}
		if rawKind, ok := t["kind"]; ok {
			if ks, ok := rawKind.(string); ok && ks != "" {
				mc.Kind = ks      // override adapter dispatch key
				mc.Label = kind   // store TOML section key as label
				delete(t, "kind") // don't pass to adapter
			}
		}
		if rawArchMap, ok := t["arch_map"]; ok {
			mc.presence["ArchMap"] = true
			mc.ArchMap = normalizeAliasMap(rawArchMap)
			delete(t, "arch_map")
		}
		if rawOSMap, ok := t["os_map"]; ok {
			mc.presence["OSMap"] = true
			mc.OSMap = normalizeAliasMap(rawOSMap)
			delete(t, "os_map")
		}
		if rawRequires, ok := t["requires"]; ok {
			mc.presence["Requires"] = true
			mc.Requires = toStringSlice(rawRequires)
			delete(t, "requires")
		}
		if rawHooks, ok := t["pre_install"]; ok {
			mc.presence["PreInstall"] = true
			mc.PreInstall = parseHooks(rawHooks)
			delete(t, "pre_install")
		}
		if rawHooks, ok := t["post_install"]; ok {
			mc.presence["PostInstall"] = true
			mc.PostInstall = parseHooks(rawHooks)
			delete(t, "post_install")
		}
		if _, ok := t["sources"]; ok {
			mc.presence["Sources"] = true
		}
		if rawSources, ok := t["sources"].([]any); ok {
			mc.Sources = parseSources(rawSources)
			delete(t, "sources")
		}
		if _, ok := t["distributions"]; ok {
			mc.presence["Distributions"] = true
		}
		if rawDistributions, ok := t["distributions"].([]any); ok {
			distributions, err := parseDistributions(rawDistributions)
			if err != nil {
				return nil, err
			}
			mc.Distributions = distributions
			delete(t, "distributions")
		}
		if rawSecretRef, ok := t["secret_ref"]; ok {
			mc.presence["SecretRef"] = true
			if ref, ok := rawSecretRef.(map[string]any); ok {
				mc.SecretRef = parseSecretReference(ref)
			}
			delete(t, "secret_ref")
		}
		if rawSecretRef, ok := t["checksum_secret_ref"]; ok {
			mc.presence["ChecksumSecretRef"] = true
			if ref, ok := rawSecretRef.(map[string]any); ok {
				mc.ChecksumSecretRef = parseSecretReference(ref)
			}
			delete(t, "checksum_secret_ref")
		}
		if rawSecretRef, ok := t["signature_secret_ref"]; ok {
			mc.presence["SignatureSecretRef"] = true
			if ref, ok := rawSecretRef.(map[string]any); ok {
				mc.SignatureSecretRef = parseSecretReference(ref)
			}
			delete(t, "signature_secret_ref")
		}
		for k, v := range t {
			mc.Config[k] = v
		}
	default:
		return nil, fmt.Errorf("invalid method value type: %T", val)
	}

	// Apply implicit platform condition if user didn't set explicit when.
	if mc.When == nil {
		if cond, ok := platformMethodConditions[kind]; ok {
			mc.When = hostcond.Clone(&cond)
			mc.presence["When"] = true
		}
	}

	return mc, nil
}

// buildMethods processes the keys of an inline-table tool declaration and
// collapses native-manager overrides into a single "native" method
// with a pkg_overrides map, while keeping non-native keys as separate methods.
//
// Native fallback inference is deliberately limited to shorthand declarations.
// Scalar/bool method forms such as `go = "example.org/tool"` or `cargo = true`
// are convenience syntax and implicitly gain a native fallback. Explicit method
// tables mean exactly what they declare and do not receive a hidden native
// candidate. Native manager overrides (for example `apt = "fd-find"`) remain
// explicit native intent rather than inferred fallback.
//
// If native is in the effective method_order (user list or canonical
// remainder), it will be tried in that position. If the tool also declares
// non-native methods, those appear as separate candidates ordered by
// method_order.
//
// Example: fd = { apt = "fd-find" }
//
//	→ [{Kind:"native", Config:{"pkg":"fd", "pkg_overrides":{"apt":"fd-find"}}}]
//
// Example: fzf = { go = "github.com/junegunn/fzf" }
//
//	→ [{Kind:"native", Config:{"pkg":"fzf"}},
//	   {Kind:"go",    Config:{"pkg":"github.com/junegunn/fzf"}}]
//
// Example: organize = { pip = "organize-tool", pipx = "organize-tool" }
//
//	→ [{Kind:"native", Config:{"pkg":"organize"}},
//	   {Kind:"pip",  ...}, {Kind:"pipx", ...}]
//
// Example: nvim = { pacman = "neovim", apt = "neovim", brew = "neovim" }
//
//	→ [{Kind:"native", Config:{"pkg":"nvim",
//	    "pkg_overrides":{"pacman":"neovim","apt":"neovim","brew":"neovim"}}}]
func buildMethods(name string, valMap map[string]any) []*MethodCandidate {
	var methods []*MethodCandidate
	nativeOverrides := map[string]any{}
	var nonNativeKeys []string
	var nativeBlockConfig map[string]any
	hasShorthandNonNative := false

	for _, k := range sortedKeys(valMap, "description", "version", "requires", "optional_requires", "requires_when", "dependency_only", "pre_install", "post_install", "tags", "method_prefer", "method_only", "candidate_order", "when", "kind") {
		if k == "native" {
			if m, ok := valMap[k].(map[string]any); ok {
				nativeBlockConfig = m
				continue
			}
			if s, ok := valMap[k].(string); ok {
				nativeBlockConfig = map[string]any{"pkg": s}
				continue
			}
		}
		if _, isStr := valMap[k].(string); isStr && methodkind.IsNativeKind(k) && k != "port" {
			nativeOverrides[k] = valMap[k]
		} else {
			nonNativeKeys = append(nonNativeKeys, k)
			switch valMap[k].(type) {
			case string, bool:
				hasShorthandNonNative = true
			}
		}
	}

	// Create a native method for explicit native intent, or infer one only when
	// a non-native shorthand is present. Explicit method tables do not trigger
	// hidden native fallback.
	if len(nativeOverrides) > 0 || hasShorthandNonNative || nativeBlockConfig != nil {
		cfg := map[string]any{"pkg": name}
		if len(nativeOverrides) > 0 {
			cfg["pkg_overrides"] = nativeOverrides
		}
		for k, v := range nativeBlockConfig {
			cfg[k] = v
		}
		methodPresence := fieldPresence{"Inferred": true}
		var when *Condition
		if rawWhen, ok := cfg["when"]; ok {
			methodPresence["When"] = true
			when = parseCondition(rawWhen)
			delete(cfg, "when")
		}
		// Hoist arch_map/os_map the same way parseMethod does, in case a
		// native = { ... } block ever needs to override the {arch}/{os}
		// spelling (native pkg names rarely template on arch/os, but the
		// mechanism should be consistent across every method Config).
		if _, ok := cfg["arch_map"]; ok {
			methodPresence["ArchMap"] = true
		}
		if _, ok := cfg["os_map"]; ok {
			methodPresence["OSMap"] = true
		}
		archMap := normalizeAliasMap(cfg["arch_map"])
		osMap := normalizeAliasMap(cfg["os_map"])
		delete(cfg, "arch_map")
		delete(cfg, "os_map")
		if _, ok := cfg["requires"]; ok {
			methodPresence["Requires"] = true
		}
		if _, ok := cfg["pre_install"]; ok {
			methodPresence["PreInstall"] = true
		}
		if _, ok := cfg["post_install"]; ok {
			methodPresence["PostInstall"] = true
		}
		methodRequires := toStringSlice(cfg["requires"])
		methodPreInstall := parseHooks(cfg["pre_install"])
		delete(cfg, "pre_install")
		methodPostInstall := parseHooks(cfg["post_install"])
		delete(cfg, "post_install")
		delete(cfg, "requires")
		var methodSources []Source
		if _, ok := cfg["sources"]; ok {
			methodPresence["Sources"] = true
		}
		if rawSources, ok := cfg["sources"].([]any); ok {
			methodSources = parseSources(rawSources)
		}
		delete(cfg, "sources")
		methods = append(methods, &MethodCandidate{
			Kind:        "native",
			Inferred:    len(nativeOverrides) == 0 && nativeBlockConfig == nil,
			When:        when,
			Config:      cfg,
			ArchMap:     archMap,
			OSMap:       osMap,
			Requires:    methodRequires,
			Sources:     methodSources,
			PreInstall:  methodPreInstall,
			PostInstall: methodPostInstall,
			presence:    methodPresence,
		})
	}

	for _, k := range nonNativeKeys {
		mc, err := parseMethod(k, valMap[k])
		if err != nil {
			// Attach the parse error to the method so callers can surface it.
			methods = append(methods, &MethodCandidate{
				Kind:   k,
				Config: map[string]any{},
				Err:    err,
			})
			continue
		}
		methods = append(methods, mc)
	}

	return methods
}

func parseSources(rawSources []any) []Source {
	var sources []Source
	for _, raw := range rawSources {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		source := Source{}
		source.Kind, _ = m["kind"].(string)
		source.Name, _ = m["name"].(string)
		source.URL, _ = m["url"].(string)
		source.Revision, _ = m["revision"].(string)
		if rawRef, ok := m["secret_ref"].(map[string]any); ok {
			source.SecretRef = parseSecretReference(rawRef)
		}
		sources = append(sources, source)
	}
	return sources
}

// parseDistributions decodes a distributions array into typed overrides.
// Value shapes are checked here as a backstop (required when, closed field
// list, string/table kinds); raw strict validation runs first and enforces
// the same contract plus regex validity, negativity, and per-method field
// policy from the methodkind metadata.
func parseDistributions(rawDistributions []any) ([]Distribution, error) {
	distributions := make([]Distribution, 0, len(rawDistributions))
	for i, raw := range rawDistributions {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("distributions[%d]: must be a table", i)
		}
		distribution, err := parseDistribution(i, m)
		if err != nil {
			return nil, err
		}
		distributions = append(distributions, distribution)
	}
	return distributions, nil
}

func parseDistribution(index int, m map[string]any) (Distribution, error) {
	var d Distribution
	rawWhen, ok := m["when"]
	if !ok {
		return d, fmt.Errorf("distributions[%d]: when is required", index)
	}
	whenMap, ok := rawWhen.(map[string]any)
	if !ok {
		return d, fmt.Errorf("distributions[%d]: when must be a table", index)
	}
	d.When = parseCondition(whenMap)
	setString := func(key string, target *string, has *bool) error {
		raw, ok := m[key]
		if !ok {
			return nil
		}
		value, ok := raw.(string)
		if !ok {
			return fmt.Errorf("distributions[%d]: %s must be a string", index, key)
		}
		*target = value
		*has = true
		return nil
	}
	for _, field := range []struct {
		key    string
		target *string
		has    *bool
	}{
		{"checksum", &d.Checksum, &d.HasChecksum},
		{"checksum_url", &d.ChecksumURL, &d.HasChecksumURL},
		{"checksum_file_format", &d.ChecksumFileFormat, &d.HasChecksumFileFormat},
		{"signature_url", &d.SignatureURL, &d.HasSignatureURL},
		{"binary", &d.Binary, &d.HasBinary},
		{"extract_to", &d.ExtractTo, &d.HasExtractTo},
	} {
		if err := setString(field.key, field.target, field.has); err != nil {
			return d, err
		}
	}
	if raw, ok := m["strip_components"]; ok {
		value, ok := raw.(int64)
		if !ok {
			return d, fmt.Errorf("distributions[%d]: strip_components must be an integer", index)
		}
		d.StripComponents = value
		d.HasStripComponents = true
	}
	if raw, ok := m["asset"]; ok {
		switch asset := raw.(type) {
		case string:
			d.Asset.Template = asset
			d.HasAsset = true
		case map[string]any:
			regex, ok := asset["regex"].(string)
			if !ok || len(asset) != 1 {
				return d, fmt.Errorf("distributions[%d]: asset table must be exactly { regex = \"...\" }", index)
			}
			d.Asset.Regex = regex
			d.HasAsset = true
		default:
			return d, fmt.Errorf("distributions[%d]: asset must be a string or { regex = \"...\" }", index)
		}
	}
	if raw, ok := m["entrypoints"]; ok {
		table, ok := raw.(map[string]any)
		if !ok {
			return d, fmt.Errorf("distributions[%d]: entrypoints must be a table", index)
		}
		entrypoints := make(map[string]string, len(table))
		for name, target := range table {
			endpoint, ok := target.(string)
			if !ok {
				return d, fmt.Errorf("distributions[%d]: entrypoints.%s must be a string", index, name)
			}
			entrypoints[name] = endpoint
		}
		d.Entrypoints = entrypoints
	}
	for key := range m {
		switch key {
		case "when", "asset", "checksum", "checksum_url", "checksum_file_format",
			"signature_url", "binary", "extract_to", "strip_components", "entrypoints":
		default:
			return d, fmt.Errorf("distributions[%d]: field %q is not specializable per distribution", index, key)
		}
	}
	return d, nil
}

// expandDistributionPlaceholders applies the method-effective {arch}/{os}
// map to one distribution's string fields, mirroring Config expansion.
func expandDistributionPlaceholders(d *Distribution, localMap map[string]string) {
	d.Asset.Template = Expand(d.Asset.Template, localMap)
	d.Asset.Regex = Expand(d.Asset.Regex, localMap)
	d.Checksum = Expand(d.Checksum, localMap)
	d.ChecksumURL = Expand(d.ChecksumURL, localMap)
	d.ChecksumFileFormat = Expand(d.ChecksumFileFormat, localMap)
	d.SignatureURL = Expand(d.SignatureURL, localMap)
	d.Binary = Expand(d.Binary, localMap)
	d.ExtractTo = Expand(d.ExtractTo, localMap)
	for name, target := range d.Entrypoints {
		d.Entrypoints[name] = Expand(target, localMap)
	}
}

func parseSecretReference(raw map[string]any) *SecretReference {
	ref := &SecretReference{}
	ref.Provider, _ = raw["provider"].(string)
	ref.Name, _ = raw["name"].(string)
	return ref
}

func toStringSlice(v any) []string {
	switch t := v.(type) {
	case []any:
		return anySliceToStrings(t)
	case string:
		return []string{t} // single-value sugar
	default:
		return nil
	}
}

func anySliceToStrings(in []any) []string {
	out := make([]string, 0, len(in))
	for i, v := range in {
		if s, ok := v.(string); ok {
			out = append(out, s)
		} else {
			log.Default.Warn("anySliceToStrings: discarding non-string element",
				"index", i,
				"type", fmt.Sprintf("%T", v),
				"value", v,
			)
		}
	}
	return out
}

func parseHooks(raw any) []Hook {
	if raw == nil {
		return nil
	}
	values, ok := raw.([]any)
	if !ok {
		values = []any{raw}
	}
	hooks := make([]Hook, 0, len(values))
	for _, value := range values {
		switch v := value.(type) {
		case string:
			hooks = append(hooks, Hook{Run: []string{"sh", "-c", v}})
		case map[string]any:
			hook := Hook{}
			if cmd, ok := v["cmd"].(string); ok {
				hook.Run = []string{"sh", "-c", cmd}
			} else if run, ok := v["run"].([]any); ok {
				hook.Run = anySliceToStrings(run)
			}
			if when, ok := v["when"].(map[string]any); ok {
				hook.When = parseCondition(when)
			}
			hooks = append(hooks, hook)
		}
	}
	return hooks
}

func expandHooks(hooks []Hook, values map[string]string) {
	for i := range hooks {
		for j := range hooks[i].Run {
			hooks[i].Run[j] = Expand(hooks[i].Run[j], values)
		}
	}
}

// sortedKeys returns the keys of m in sorted order, excluding those in exclude.
func sortedKeys(m map[string]any, exclude ...string) []string {
	excludeSet := make(map[string]bool, len(exclude))
	for _, k := range exclude {
		excludeSet[k] = true
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if !excludeSet[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// findLineInFile returns the 1-based line number of the first occurrence of key in the file.
// Used to augment error messages with file positions when go-toml/v2 doesn't expose them.
func findLineInFile(path, key string) (int, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- This diagnostic helper rereads the same explicitly selected config file.
	if err != nil {
		return 0, err
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.Contains(line, key+" ") || strings.Contains(line, key+"=") || strings.Contains(line, key+".") {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("key %q not found", key)
}

// Validate checks a parsed Schema for references to method kinds that no
// adapter will ever satisfy. Unknown kinds in Defaults.MethodOrder or any
// MethodCandidate.Kind cause a tool whose only candidates are unknown to
// be silently skipped by the executor at runtime — Validate surfaces that
// at parse time instead. knownKinds is typically exec.RegisteredKinds();
// it is a parameter rather than an import so internal/config stays free of a
// circular dependency on internal/exec.
//
// Unknown declared method kinds are hard errors even when another candidate
// could succeed: silently skipping a typo makes the effective schema harder
// to audit. Defaults.MethodOrder entries remain warnings because they are a
// global preference and may intentionally name an adapter not registered by
// the current binary.
func Validate(s *Schema, knownKinds []string) ([]string, error) {
	set := make(map[string]struct{}, len(knownKinds))
	for _, k := range knownKinds {
		set[k] = struct{}{}
	}
	sortedKnownKinds := make([]string, 0, len(set))
	for kind := range set {
		sortedKnownKinds = append(sortedKnownKinds, kind)
	}
	sort.Strings(sortedKnownKinds)

	var hardErrors []string
	var warnings []string

	for _, kind := range s.Defaults.MethodOrder {
		if methodkind.IsNativeKind(kind) {
			continue // valid: native manager name, resolved at execution time
		}
		if _, isBucket := DefaultBuckets[kind]; isBucket {
			warnings = append(warnings, fmt.Sprintf(
				"defaults.method_order entry %q is a bucket name → expands to %v",
				kind, DefaultBuckets[kind]))
			continue
		}
		if _, ok := set[kind]; !ok {
			warnings = append(warnings, fmt.Sprintf(
				"warning: defaults.method_order lists unknown kind %q (no adapter registered for this name)",
				kind,
			))
		}
	}

	orderSet := make(map[string]struct{}, len(s.Defaults.MethodOrder))
	for _, k := range s.Defaults.MethodOrder {
		orderSet[k] = struct{}{}
	}
	// Sort tool names for deterministic diagnostics.
	names := make([]string, 0, len(s.Tools))
	for name := range s.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, toolName := range names {
		tool := s.Tools[toolName]
		if tool.hasClosedCandidates {
			if len(tool.MethodOnly) != 0 || len(tool.MethodPrefer) != 0 {
				hardErrors = append(hardErrors, fmt.Sprintf("tool %q: candidate_order conflicts with method_only or method_prefer", toolName))
			}
			for _, identity := range tool.closedCandidates {
				found := false
				for _, candidate := range tool.Methods {
					if candidate.Kind == identity.kind && candidate.Label == identity.label {
						found = true
						break
					}
				}
				if !found {
					hardErrors = append(hardErrors, fmt.Sprintf("tool %q: candidate_order references an absent candidate", toolName))
				}
			}
		}
		if tool.Version != "" {
			capable := false
			// Eligibility must respect method_only, not count a candidate
			// that the user explicitly excluded from this tool.
			for _, mc := range tool.Methods {
				if mc == nil {
					continue
				}
				if given, has := mc.Config["version"]; has && given != tool.Version {
					hardErrors = append(hardErrors, fmt.Sprintf("tool %q: %s method version %q conflicts with tool-wide version %q", toolName, mc.Kind, given, tool.Version))
				}
			}
			for _, mc := range SelectMethods(tool, s.Defaults.MethodOrder, "") {
				if ok, _ := ToolVersionCapability(tool, mc); ok {
					capable = true
					break
				}
			}
			if !capable {
				hardErrors = append(hardErrors, fmt.Sprintf("tool %q: version %q requires at least one exact-version-capable method", toolName, tool.Version))
			}
		}

		// Zero-method tools are valid (dependency groups — StatusVirtual). Skip method validation.
		if len(tool.Methods) == 0 {
			continue
		}

		var unknownKinds []string
		for _, mc := range tool.Methods {
			if _, ok := set[mc.Kind]; !ok {
				unknownKinds = append(unknownKinds, mc.Kind)
			}
		}
		if len(unknownKinds) > 0 {
			sort.Strings(unknownKinds)
			for _, uk := range unknownKinds {
				msg := fmt.Sprintf(
					"method kind %q for tool %q is not a registered adapter — if this is a variant of an existing method kind (e.g. \"http-musl\" of \"http\"), add kind = \"<kind>\" to the method block",
					uk, toolName,
				)
				if known, ok := bestKnownKindPrefix(uk, sortedKnownKinds); ok {
					msg += fmt.Sprintf(
						"\n  note: %q looks like a variant of %q — set kind = %q in the method block",
						uk, known, known,
					)
				}
				hardErrors = append(hardErrors, msg)
			}
		}

		for _, mc := range tool.Methods {
			if mc.Err != nil {
				hardErrors = append(hardErrors, fmt.Sprintf(
					"tool %q: %v",
					toolName, mc.Err,
				))
			}
		}

		// Part C: warn if tool name matches a known method kind.
		if _, ok := set[toolName]; ok {
			warnings = append(warnings, fmt.Sprintf(
				"tool %q has the same name as method kind %q — ensure this is intentional",
				toolName, toolName,
			))
		}

		// Part B: warn if some method kinds are absent from method_order.
		var inOrder, notInOrder []string
		for _, mc := range tool.Methods {
			if methodkind.IsNativeKind(mc.Kind) {
				continue // native manager aliases resolve to "native" at runtime
			}
			if _, ok := orderSet[mc.Kind]; ok {
				inOrder = append(inOrder, mc.Kind)
			} else {
				notInOrder = append(notInOrder, mc.Kind)
			}
		}
		if len(inOrder) > 0 && len(notInOrder) > 0 {
			for _, kind := range notInOrder {
				warnings = append(warnings, fmt.Sprintf(
					"tool %q has method %q which is not in method_order — it will be tried after all ordered methods",
					toolName, kind,
				))
			}
		}
	}

	// Validate per-tool method preference entries (method_prefer, method_only).
	for _, toolName := range names {
		tool := s.Tools[toolName]

		// Every selector must match a declared candidate by label or kind.
		checkOrderSlice := func(slice []string, fieldName string) {
			for _, selector := range slice {
				if !selectorMatchesDeclaredMethod(selector, tool.Methods) {
					hardErrors = append(hardErrors, fmt.Sprintf(
						"tool %q: %s entry %q does not match a declared method label or kind",
						toolName, fieldName, selector,
					))
				}
			}
		}

		if len(tool.MethodPrefer) > 0 {
			checkOrderSlice(tool.MethodPrefer, "method_prefer")
		}
		if len(tool.MethodOnly) > 0 {
			checkOrderSlice(tool.MethodOnly, "method_only")
		}
	}

	if len(hardErrors) > 0 {
		return warnings, &ParseSchemaError{Err: errors.New(strings.Join(hardErrors, "\n"))}
	}
	return warnings, nil
}

func bestKnownKindPrefix(unknown string, knownKinds []string) (string, bool) {
	best := ""
	for _, known := range knownKinds {
		if !strings.HasPrefix(unknown, known) {
			continue
		}
		if len(known) > len(best) || len(known) == len(best) && known < best {
			best = known
		}
	}
	return best, best != ""
}

func selectorMatchesDeclaredMethod(selector string, methods []*MethodCandidate) bool {
	selectors := []string{selector}
	if bucket, ok := DefaultBuckets[selector]; ok {
		selectors = bucket
	}
	for _, candidateSelector := range selectors {
		if methodkind.IsNativeKind(candidateSelector) && candidateSelector != "port" {
			candidateSelector = "native"
		}
		for _, method := range methods {
			if methodMatchesSelector(method, candidateSelector) {
				return true
			}
		}
	}
	return false
}
