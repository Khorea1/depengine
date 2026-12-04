package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
	"github.com/spf13/cobra"
)

func newMigratePreviewCmd() *cobra.Command {
	var path, kind, projectPath string
	var catalogRoots []string
	var isolated, noCatalog bool
	cmd := &cobra.Command{
		Use: "migrate-preview", GroupID: groupInspect,
		Short: "Preview a conservative candidate-grammar migration without writing files",
		Long:  "Print reviewable TOML for supported project, manifest or catalog-recipe declarations. Use --isolated only when no other layers contribute. For a manifest with a project, use --project and either --no-catalog or explicit --catalog roots; migrations that change effective behavior or provenance are rejected. Lock and state are never rewritten.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if path == "" {
				return fmt.Errorf("provide --file")
			}
			raw, err := os.ReadFile(path) // #nosec G304 -- explicit operator-selected input
			if err != nil {
				return err
			}
			output, count, err := previewCandidateMigration(path, kind, raw)
			if err != nil {
				return err
			}
			contextDescription := "isolated " + kind
			if kind == "manifest" && !isolated && projectPath != "" && (noCatalog != (len(catalogRoots) > 0)) {
				project, err := os.ReadFile(projectPath) // #nosec G304 -- explicit operator-selected input
				if err != nil {
					return err
				}
				catalog, err := catalogFromFlags(catalogRoots, noCatalog)
				if err != nil {
					return err
				}
				if err := verifyIdentityProjectMigration(projectPath, project, path, raw, output, catalog); err != nil {
					return err
				}
				contextDescription = "manifest and project with explicitly selected catalog context"
			} else if !isolated || projectPath != "" || noCatalog || len(catalogRoots) > 0 {
				return fmt.Errorf("use --isolated, or for a manifest use --project with --no-catalog or explicit --catalog roots")
			}
			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "Effective diff for %s (%d named tools; candidate values are omitted):\n  compared candidate identities, configurations and current order: unchanged\n  config.pkg: unchanged (<redacted>)\n  scope: supplied context, resolved tools and default optional selection only; other projects, filtered manifest or catalog tools, and other optional selections were not compared\n  named-tool policy: replaced by a closed identity order; future lower-layer candidates are excluded\n  upper candidate merge: field merge -> whole-candidate replacement for explicit candidates\n  inferred fallbacks retain their legacy shorthand; simple tools remain unchanged\nComments are preserved where supported; other placements are refused. Formatting may be rewritten. Preview TOML may contain credentials. No files written. Existing locks may require deliberate update.\n", contextDescription, count); err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(output)
			return err
		},
	}
	cmd.Flags().StringVar(&path, "file", "", "Declaration file to preview")
	cmd.Flags().StringVar(&kind, "kind", "project", "Declaration kind: project, manifest, or recipe")
	cmd.Flags().BoolVar(&isolated, "isolated", false, "Confirm no other layers contribute")
	cmd.Flags().StringVar(&projectPath, "project", "", "Project to resolve with a manifest migration")
	cmd.Flags().StringArrayVar(&catalogRoots, "catalog", nil, "Recipe catalog root (repeatable; includes builtin recipes)")
	cmd.Flags().BoolVar(&noCatalog, "no-catalog", false, "Confirm no catalog layer contributes")
	return cmd
}

func previewCandidateMigration(path, kind string, raw []byte) ([]byte, int, error) {
	section, version := "tools", "schema_version"
	parse := config.ParseProjectSchemaBytes
	switch kind {
	case "project":
	case "manifest":
		section, parse = "packages", config.ParseManifestBytes
	case "recipe":
		section, version, parse = "packages", "recipe_version", config.ParseRecipeBytes
	default:
		return nil, 0, fmt.Errorf("kind must be project, manifest, or recipe")
	}
	var doc map[string]any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, 0, fmt.Errorf("invalid declaration TOML")
	}
	prefix, err := migrationCommentPrefix(raw)
	if err != nil {
		return previewCommentedShorthand(path, raw, section, doc, parse)
	}
	if doc[version] != int64(1) {
		return nil, 0, fmt.Errorf("unsupported declaration version")
	}
	tools, ok := doc[section].(map[string]any)
	if !ok || len(tools) == 0 {
		return nil, 0, fmt.Errorf("migration requires named tool declarations")
	}
	original, err := parse(path, raw, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid declaration")
	}
	count := 0
	for name, value := range tools {
		if name == "simple" {
			continue
		}
		count++
		entry, ok := value.(map[string]any)
		before := original.Tools[name]
		if !ok || before == nil {
			return nil, 0, fmt.Errorf("migration requires named tool tables")
		}
		if _, exists := entry["candidates"]; exists {
			return nil, 0, fmt.Errorf("already explicit candidates require manual review")
		}
		if _, exists := entry["candidate_order"]; exists {
			return nil, 0, fmt.Errorf("existing candidate order requires manual review")
		}
		inferred := false
		for _, method := range before.Methods {
			inferred = inferred || method.Inferred
		}
		if inferred {
			order := make([]any, 0, len(before.Methods))
			for _, method := range config.SelectMethods(before, original.Defaults.MethodOrder, "native") {
				id := map[string]any{"kind": method.Kind}
				if method.Label != "" {
					id["label"] = method.Label
				}
				order = append(order, id)
			}
			delete(entry, "method_prefer")
			delete(entry, "method_only")
			entry["candidate_order"] = order
			continue
		}
		candidates := make([]any, 0, len(before.Methods))
		for _, method := range before.Methods {
			identity := map[string]any{"kind": method.Kind}
			if method.Label != "" {
				identity["label"] = method.Label
			}
			cfg := map[string]any{}
			if method.Kind == "native" && method.Label == "" {
				cfg["pkg"] = name
				switch value := entry["native"].(type) {
				case string:
					cfg["pkg"] = value
					delete(entry, "native")
				case map[string]any:
					for key, val := range value {
						cfg[key] = val
					}
					delete(entry, "native")
				}
				overrides := map[string]any{}
				for key, value := range entry {
					if _, ok := value.(string); ok && key != "port" && methodkind.IsNativeKind(key) {
						overrides[key] = value
						delete(entry, key)
					}
				}
				if len(overrides) > 0 {
					cfg["pkg_overrides"] = overrides
				}
			} else {
				key := method.Kind
				if method.Label != "" {
					key = method.Label
				}
				value, exists := entry[key]
				if !exists {
					return nil, 0, fmt.Errorf("candidate declaration cannot be translated safely")
				}
				switch value := value.(type) {
				case string:
					cfg["pkg"] = value
				case bool:
					if !value {
						return nil, 0, fmt.Errorf("candidate declaration cannot be translated safely")
					}
					cfg["pkg"] = ""
				case map[string]any:
					for key, val := range value {
						if key != "kind" {
							cfg[key] = val
						}
					}
				default:
					return nil, 0, fmt.Errorf("candidate declaration cannot be translated safely")
				}
				delete(entry, key)
			}
			identity["config"] = cfg
			candidates = append(candidates, identity)
		}
		order := make([]any, 0, len(before.Methods))
		for _, method := range config.SelectMethods(before, original.Defaults.MethodOrder, "native") {
			id := map[string]any{"kind": method.Kind}
			if method.Label != "" {
				id["label"] = method.Label
			}
			order = append(order, id)
		}
		delete(entry, "method_prefer")
		delete(entry, "method_only")
		entry["candidates"], entry["candidate_order"] = candidates, order
	}
	output, err := toml.Marshal(doc)
	if err != nil {
		return nil, 0, fmt.Errorf("encode migration: %w", err)
	}
	migrated, err := parse(path, output, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("generated migration was rejected")
	}
	if !reflect.DeepEqual(original.Defaults, migrated.Defaults) || original.AllowNewTools != migrated.AllowNewTools {
		return nil, 0, fmt.Errorf("declaration defaults differ")
	}
	for name, before := range original.Tools {
		after := migrated.Tools[name]
		if after == nil || !equivalentMigrationCandidates(before, after, original.Defaults.MethodOrder, migrated.Defaults.MethodOrder) {
			return nil, 0, fmt.Errorf("candidate equivalence could not be established across native managers")
		}
	}
	output = append(prefix, output...)
	return output, count, nil
}

func previewCommentedShorthand(path string, raw []byte, section string, doc map[string]any, parse func(string, []byte, map[string]string) (*config.Schema, error)) ([]byte, int, error) {
	original, err := parse(path, raw, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid declaration")
	}
	tools, ok := doc[section].(map[string]any)
	if !ok || len(tools) == 0 {
		return nil, 0, fmt.Errorf("migration requires named tool declarations")
	}
	orders := make(map[string]string, len(tools))
	for name, value := range tools {
		if name == "simple" {
			continue
		}
		entry, ok := value.(map[string]any)
		tool := original.Tools[name]
		if !ok || tool == nil {
			return nil, 0, fmt.Errorf("comments cannot be preserved for this declaration")
		}
		for _, key := range []string{"candidates", "candidate_order", "method_prefer", "method_only"} {
			if _, exists := entry[key]; exists {
				return nil, 0, fmt.Errorf("comments cannot be preserved with existing candidate or method policy")
			}
		}
		var line strings.Builder
		line.WriteString("candidate_order = [")
		for i, method := range config.SelectMethods(tool, original.Defaults.MethodOrder, "native") {
			if i > 0 {
				line.WriteString(", ")
			}
			line.WriteString("{ kind = ")
			kind, err := migrationTOMLString(method.Kind)
			if err != nil {
				return nil, 0, err
			}
			line.WriteString(kind)
			if method.Label != "" {
				line.WriteString(", label = ")
				label, err := migrationTOMLString(method.Label)
				if err != nil {
					return nil, 0, err
				}
				line.WriteString(label)
			}
			line.WriteString(" }")
		}
		line.WriteString("]\n")
		orders[name] = line.String()
	}
	var output bytes.Buffer
	var parser unstable.Parser
	parser.Reset(raw)
	last, inserted := 0, 0
	for parser.NextExpression() {
		node := parser.Expression()
		if node.Kind != unstable.Table {
			continue
		}
		keys := node.Key()
		var names []string
		var end int
		for keys.Next() {
			key := keys.Node()
			names = append(names, string(key.Data))
			end = int(key.Raw.Offset + key.Raw.Length)
		}
		if len(names) != 2 || names[0] != section {
			continue
		}
		line, exists := orders[names[1]]
		if !exists {
			continue
		}
		newline := bytes.IndexByte(raw[end:], '\n')
		if newline < 0 {
			return nil, 0, fmt.Errorf("comments cannot be preserved for this declaration")
		}
		end += newline + 1
		output.Write(raw[last:end])
		output.WriteString(line)
		last = end
		inserted++
	}
	if parser.Error() != nil || inserted != len(orders) {
		return nil, 0, fmt.Errorf("comments cannot be preserved for this declaration")
	}
	output.Write(raw[last:])
	migrated, err := parse(path, output.Bytes(), nil)
	if err != nil {
		return nil, 0, fmt.Errorf("generated migration was rejected")
	}
	for name, before := range original.Tools {
		after := migrated.Tools[name]
		if after == nil || !equivalentMigrationCandidates(before, after, original.Defaults.MethodOrder, migrated.Defaults.MethodOrder) {
			return nil, 0, fmt.Errorf("candidate equivalence could not be established across native managers")
		}
	}
	return output.Bytes(), inserted, nil
}

func migrationTOMLString(value string) (string, error) {
	encoded, err := toml.Marshal(struct {
		Value string `toml:"value"`
	}{Value: value})
	if err != nil {
		return "", fmt.Errorf("could not encode candidate identity")
	}
	_, literal, ok := bytes.Cut(encoded, []byte("="))
	if !ok {
		return "", fmt.Errorf("could not encode candidate identity")
	}
	return string(bytes.TrimSpace(literal)), nil
}

func migrationCommentPrefix(raw []byte) ([]byte, error) {
	if bytes.IndexByte(raw, '#') < 0 {
		return nil, nil
	}
	var prefix bytes.Buffer
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(raw)
	seenValue := false
	var hasComment func(*unstable.Node) bool
	hasComment = func(node *unstable.Node) bool {
		for node != nil {
			if node.Kind == unstable.Comment || hasComment(node.Child()) {
				return true
			}
			node = node.Next()
		}
		return false
	}
	for parser.NextExpression() {
		node := parser.Expression()
		if !seenValue && node.Kind == unstable.Comment && node.Child() == nil && node.Next() == nil {
			prefix.Write(parser.Raw(node.Raw))
			prefix.WriteByte('\n')
			continue
		}
		seenValue = true
		if hasComment(node) {
			return nil, fmt.Errorf("comments within declarations cannot be preserved")
		}
	}
	if parser.Error() != nil {
		return nil, fmt.Errorf("invalid declaration TOML")
	}
	return prefix.Bytes(), nil
}

func equivalentMigrationCandidates(before, after *config.Tool, beforeOrder, afterOrder []string) bool {
	av, bv := reflect.ValueOf(before).Elem(), reflect.ValueOf(after).Elem()
	for field := range av.NumField() {
		info := av.Type().Field(field)
		if info.PkgPath != "" || info.Name == "Methods" || info.Name == "MethodPrefer" || info.Name == "MethodOnly" {
			continue
		}
		if !reflect.DeepEqual(av.Field(field).Interface(), bv.Field(field).Interface()) {
			return false
		}
	}
	ap, bp := av.FieldByName("presence"), bv.FieldByName("presence")
	for _, key := range ap.MapKeys() {
		if key.String() == "MethodPrefer" || key.String() == "MethodOnly" {
			continue
		}
		value := bp.MapIndex(key)
		if !value.IsValid() || ap.MapIndex(key).Bool() != value.Bool() {
			return false
		}
	}
	for _, key := range bp.MapKeys() {
		if key.String() != "MethodPrefer" && key.String() != "MethodOnly" && !ap.MapIndex(key).IsValid() {
			return false
		}
	}
	if len(before.Methods) != len(after.Methods) {
		return false
	}
	for _, a := range before.Methods {
		found := false
		for _, b := range after.Methods {
			if a.Kind == b.Kind && a.Label == b.Label {
				if !equivalentMigrationMethod(a, b) || found {
					return false
				}
				found = true
			}
		}
		if !found {
			return false
		}
	}
	managers := append(native.ManagerNames(), "", "native")
	managers = append(managers, beforeOrder...)
	managers = append(managers, before.MethodPrefer...)
	managers = append(managers, config.ExpandBuckets(beforeOrder)...)
	managers = append(managers, config.ExpandBuckets(before.MethodPrefer)...)
	managers = append(managers, config.ExpandBuckets(before.MethodOnly)...)
	managers = append(managers, before.MethodOnly...)
	for _, manager := range managers {
		a := config.SelectMethods(before, beforeOrder, manager)
		b := config.SelectMethods(after, afterOrder, manager)
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if !equivalentMigrationMethod(a[i], b[i]) {
				return false
			}
		}
	}
	return true
}

func equivalentMigrationMethod(a, b *config.MethodCandidate) bool {
	av, bv := reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem()
	for field := range av.NumField() {
		if av.Type().Field(field).Name == "DeclaredCandidate" {
			ac, bc := a.DeclaredCandidate, b.DeclaredCandidate
			if (ac == nil) != (bc == nil) || (ac != nil && !equivalentMigrationMethod(ac, bc)) {
				return false
			}
			continue
		}
		if av.Type().Field(field).PkgPath == "" && !reflect.DeepEqual(av.Field(field).Interface(), bv.Field(field).Interface()) {
			return false
		}
	}
	ap, bp := av.FieldByName("presence"), bv.FieldByName("presence")
	if ap.Len() != bp.Len() {
		return false
	}
	for _, key := range ap.MapKeys() {
		value := bp.MapIndex(key)
		if !value.IsValid() || ap.MapIndex(key).Bool() != value.Bool() {
			return false
		}
	}
	return true
}

func verifyIdentityProjectMigration(projectPath string, projectRaw []byte, manifestPath string, beforeRaw, afterRaw []byte, catalogs ...*config.Catalog) error {
	var catalog *config.Catalog
	if len(catalogs) > 0 {
		catalog = catalogs[0]
	}
	resolve := func(raw []byte) (*config.LayerResolution, error) {
		project, err := config.ParseProjectSchemaBytes(projectPath, projectRaw, nil)
		if err != nil {
			return nil, fmt.Errorf("invalid project declaration")
		}
		manifest, err := config.ParseManifestBytes(manifestPath, raw, nil)
		if err != nil {
			return nil, fmt.Errorf("invalid manifest declaration")
		}
		resolution, err := config.ResolveLayersWithOptional(project, manifest, catalog, nil, true, nil)
		if err != nil {
			return nil, fmt.Errorf("could not resolve layers")
		}
		return resolution, nil
	}
	before, err := resolve(beforeRaw)
	if err != nil {
		return err
	}
	after, err := resolve(afterRaw)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before.Schema.Defaults, after.Schema.Defaults) ||
		before.Schema.AllowNewTools != after.Schema.AllowNewTools ||
		!reflect.DeepEqual(before.Warnings, after.Warnings) ||
		len(before.Schema.Tools) != len(after.Schema.Tools) {
		return fmt.Errorf("effective declaration differs")
	}
	for name, tool := range before.Schema.Tools {
		other := after.Schema.Tools[name]
		if other == nil || !equivalentMigrationCandidates(tool, other, before.Schema.Defaults.MethodOrder, after.Schema.Defaults.MethodOrder) {
			return fmt.Errorf("effective candidates or tool metadata differ")
		}
		if !reflect.DeepEqual(
			collectWhyCandidateProvenance(tool, before.Schema.Provenance[name]),
			collectWhyCandidateProvenance(other, after.Schema.Provenance[name]),
		) {
			return fmt.Errorf("candidate provenance differs")
		}
	}
	if len(before.Schema.Provenance) != len(after.Schema.Provenance) {
		return fmt.Errorf("field provenance differs")
	}
	for name, oldFields := range before.Schema.Provenance {
		newFields, ok := after.Schema.Provenance[name]
		if !ok {
			return fmt.Errorf("field provenance differs")
		}
		index := 0
		for _, field := range newFields {
			if field.Field == "CandidateOrder" && field.Source == config.LayerManifest {
				continue
			}
			if index >= len(oldFields) {
				return fmt.Errorf("field provenance differs")
			}
			oldJSON, oldErr := json.Marshal(oldFields[index])
			newJSON, newErr := json.Marshal(field)
			if oldErr != nil || newErr != nil || !bytes.Equal(oldJSON, newJSON) {
				return fmt.Errorf("field provenance differs")
			}
			index++
		}
		if index != len(oldFields) {
			return fmt.Errorf("field provenance differs")
		}
	}
	return nil
}
