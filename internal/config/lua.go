package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Khorea1/depengine/internal/formatversion"
	"github.com/Khorea1/depengine/internal/luadata"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
)

// ReadDeclaration bounds Lua input before allocating the source buffer.
func ReadDeclaration(path string) ([]byte, error) {
	if filepath.Ext(path) != ".lua" {
		return os.ReadFile(path) // #nosec G304 -- explicitly selected declaration
	}
	f, err := os.Open(path) // #nosec G304 -- explicitly selected declaration
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, luadata.MaxSource+1))
}

// Lua is a frontend to the strict document parser, never a second planner.
// Mark the role separately: a want must resolve, a group must stay virtual,
// and a strategies list replaces the whole lower candidate policy.
type luaRole uint8

const (
	luaWant luaRole = iota + 1
	luaGroup
	luaStrategies
)

func luaDocument(src []byte, section, versionField string, recipe bool) (map[string]any, map[string]luaRole, error) {
	root, err := luadata.Eval(src)
	if err != nil {
		return nil, nil, err
	}
	tools := map[string]any{}
	roles := map[string]luaRole{}
	doc := map[string]any{section: tools, versionField: int64(formatversion.CurrentManifestVersion)}
	project := section == "tools"
	var items []any
	prefix := ""
	switch {
	case project:
		if err := onlyKeys(root, "$", "schema_version", "defaults", "tools"); err != nil {
			return nil, nil, err
		}
		doc[versionField] = root[versionField]
		if defaults, ok := root["defaults"]; ok {
			record, _ := defaults.(map[string]any)
			emptyLists(record, "method_prefer", "method_order", "optional_dependencies")
			doc["defaults"] = defaults
		}
		emptyLists(root, "tools")
		items, _ = root["tools"].([]any)
		prefix = "tools"
	case !recipe && root["recipes"] != nil:
		if err := onlyKeys(root, "$", "recipes"); err != nil {
			return nil, nil, err
		}
		items, _ = root["recipes"].([]any)
		prefix = "recipes"
	default:
		items = []any{root}
	}
	if items == nil || (!project && len(items) == 0) {
		return nil, nil, fmt.Errorf("%s: expected a list of declarations", prefix)
	}
	for i, raw := range items {
		path := "$"
		if prefix != "" {
			path = fmt.Sprintf("%s[%d]", prefix, i+1)
		}
		entry, ok := raw.(map[string]any)
		if name, isString := raw.(string); project && isString {
			entry = map[string]any{"name": name}
			ok = true
		}
		if !ok {
			return nil, nil, fmt.Errorf("%s: expected a record", path)
		}
		name, _ := entry["name"].(string)
		if !validLuaName(name) || name == "simple" {
			return nil, nil, fmt.Errorf("%s.name: expected a nonempty literal tool name (simple is reserved)", path)
		}
		if _, duplicate := tools[name]; duplicate {
			return nil, nil, fmt.Errorf("%s.name: duplicate tool %q", path, name)
		}
		role, err := lowerLuaTool(entry, name, path, project)
		if err != nil {
			return nil, nil, err
		}
		tools[name] = entry
		roles[name] = role
	}
	return doc, roles, nil
}

func validLuaName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "{}") && !strings.ContainsFunc(name, unicode.IsControl)
}

func onlyKeys(record map[string]any, path string, allowed ...string) error {
	if keys := sortedKeys(record, allowed...); len(keys) > 0 {
		return fmt.Errorf("%s.%s: unknown field", path, keys[0])
	}
	return nil
}

func emptyLists(record map[string]any, keys ...string) {
	for _, key := range keys {
		if m, ok := record[key].(map[string]any); ok && len(m) == 0 {
			record[key] = []any{}
		}
	}
}

func lowerLuaTool(tool map[string]any, name, path string, project bool) (luaRole, error) {
	delete(tool, "name")
	allowed := []string{"strategies"}
	if project {
		allowed = append(allowed, "group", "description", "version", "requires", "optional_requires", "requires_when", "dependency_only", "tags", "pre_install", "post_install", "method_only", "method_prefer")
		emptyLists(tool, "requires", "optional_requires", "tags", "method_only", "method_prefer")
	}
	if err := onlyKeys(tool, path, allowed...); err != nil {
		return 0, err
	}
	if group, present := tool["group"]; present {
		delete(tool, "group")
		required, _ := tool["requires"].([]any)
		optional, _ := tool["optional_requires"].([]any)
		if group != true || len(required)+len(optional) == 0 {
			return 0, fmt.Errorf("%s.group: expected true and at least one dependency", path)
		}
		if err := onlyKeys(tool, path, "description", "requires", "optional_requires", "requires_when", "dependency_only", "tags"); err != nil {
			return 0, err
		}
		return luaGroup, nil
	}
	if project && tool["strategies"] == nil {
		return luaWant, nil
	}
	emptyLists(tool, "strategies")
	list, ok := tool["strategies"].([]any)
	if !ok {
		return 0, fmt.Errorf("%s.strategies: required list", path)
	}
	delete(tool, "strategies")
	candidates := make([]any, len(list))
	order := make([]any, len(list))
	seen := map[candidateIdentity]bool{}
	for i, raw := range list {
		p := fmt.Sprintf("%s.strategies[%d]", path, i+1)
		cfg, ok := raw.(map[string]any)
		if !ok {
			return 0, fmt.Errorf("%s: expected strategy record", p)
		}
		kind, _ := cfg["method"].(string)
		contract, known := methodkind.Lookup(kind)
		if !known || !methodkind.IsKnownKind(kind) {
			return 0, fmt.Errorf("%s.method: expected registered method, got %q", p, kind)
		}
		delete(cfg, "method")
		candidate := map[string]any{"kind": kind, "config": cfg}
		selector := map[string]any{"kind": kind}
		label, _ := cfg["label"].(string)
		if _, present := cfg["label"]; present {
			if !validLuaName(label) {
				return 0, fmt.Errorf("%s.label: expected nonempty literal label", p)
			}
			delete(cfg, "label")
			candidate["label"], selector["label"] = label, label
		}
		id := candidateIdentity{kind, label}
		if seen[id] {
			return 0, fmt.Errorf("%s: duplicate strategy (%q, %q)", p, kind, label)
		}
		seen[id] = true
		if err := prepareLuaConfig(name, p, kind, contract, cfg); err != nil {
			return 0, err
		}
		candidates[i], order[i] = candidate, selector
	}
	tool["candidates"], tool["candidate_order"] = candidates, order
	return luaStrategies, nil
}

// Keep the method vocabulary in methodkind. Only the implicit package policy
// and the stricter asset/digest pairing are specific to Lua v0.
func prepareLuaConfig(name, path, kind string, contract *methodkind.Contract, cfg map[string]any) error {
	if _, ok := cfg["kind"]; ok {
		return fmt.Errorf("%s.kind: use method", path)
	}
	emptyLists(cfg, "requires", "sources", "distributions")
	for key, field := range contract.Fields {
		if field.Type == methodkind.StringList {
			emptyLists(cfg, key)
		}
	}
	if deps, ok := cfg["requires"].([]any); ok {
		for i, dep := range deps {
			s, _ := dep.(string)
			if !validLuaName(s) {
				return fmt.Errorf("%s.requires[%d]: expected tool name", path, i+1)
			}
		}
	}
	if pkg, has := cfg["pkg"]; has {
		if s, ok := pkg.(string); !ok || strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s.pkg: expected nonempty package name", path)
		}
	} else {
		switch contract.Kind {
		case "native", "aur", "cargo", "pipx", "uv", "npm", "pnpm", "bun", "gem", "snap":
			if cfg["pkg_overrides"] == nil {
				cfg["pkg"] = name
			}
		case "go", "composer", "flatpak", "asdf":
			return fmt.Errorf("%s.pkg: required for %s", path, kind)
		}
	}
	if overrides, ok := cfg["pkg_overrides"].(map[string]any); ok {
		if kind != "native" {
			return fmt.Errorf("%s.pkg_overrides: only supported by native", path)
		}
		if cfg["pkg"] == nil && len(overrides) == 0 {
			return fmt.Errorf("%s.pkg_overrides: empty map without pkg", path)
		}
		for _, key := range sortedMapKeys(overrides) {
			if !native.IsNativeManagerName(key) && key != "pkg" {
				return fmt.Errorf("%s.pkg_overrides.%s: unknown manager", path, key)
			}
			if s, ok := overrides[key].(string); !ok || strings.TrimSpace(s) == "" {
				return fmt.Errorf("%s.pkg_overrides.%s: expected nonempty package", path, key)
			}
		}
	}
	checksum, _ := cfg["checksum"].(string)
	if err := contract.ValidateChecksum(checksum); err != nil {
		return fmt.Errorf("%s.checksum: %w", path, err)
	}
	entries, _ := cfg["distributions"].([]any)
	for i, raw := range entries {
		d, _ := raw.(map[string]any)
		override, _ := d["checksum"].(string)
		if err := contract.ValidateChecksum(override); err != nil {
			return fmt.Errorf("%s.distributions[%d].checksum: %w", path, i+1, err)
		}
		if checksum != "" && !strings.HasSuffix(checksum, ":auto") && d["asset"] != nil && (override == "" || strings.HasSuffix(override, ":auto")) {
			return fmt.Errorf("%s.distributions[%d].checksum: changing a pinned asset requires a literal checksum", path, i+1)
		}
	}
	return nil
}

// Translate strict Go diagnostics back to one-based Lua authoring paths.
var luaIndex = regexp.MustCompile(`\[([0-9]+)\]`)

func luaDiagnostic(err error) error {
	lines := strings.Split(err.Error(), "\n")
	for i, line := range lines {
		path, detail, found := strings.Cut(line, ": ")
		if !found {
			continue
		}
		path = luaIndex.ReplaceAllStringFunc(path, func(index string) string {
			n, parseErr := strconv.Atoi(index[1 : len(index)-1])
			if parseErr != nil {
				return index
			}
			return fmt.Sprintf("[%d]", n+1)
		})
		path = strings.ReplaceAll(path, ".candidates[", ".strategies[")
		path = strings.ReplaceAll(path, "].config.", "].")
		lines[i] = path + ": " + detail
	}
	return errors.New(strings.Join(lines, "\n"))
}

func validateLuaRoles(project, merged *Schema) error {
	for _, name := range sortedToolNames(project.Tools) {
		tool := merged.Tools[name]
		switch project.Tools[name].luaRole {
		case luaWant:
			if len(tool.Methods) == 0 && !tool.HasClosedCandidateOrder() {
				return &ParseSchemaError{Err: fmt.Errorf("tools.%s: unresolved requirement; provide strategies, a manifest or a catalog recipe", name)}
			}
		case luaGroup:
			if len(tool.Methods) != 0 || tool.HasClosedCandidateOrder() {
				return &ParseSchemaError{Err: fmt.Errorf("tools.%s: group conflicts with an installation recipe", name)}
			}
		}
	}
	return nil
}
