package config

import (
	"fmt"
	"strings"
)

// OptionalMode distinguishes an empty selection from all or a named subset.
type OptionalMode uint8

const (
	OptionalNone OptionalMode = iota
	OptionalAll
	OptionalSelected
)

type OptionalSelection struct {
	Mode  OptionalMode
	Names []string
}

// ParseOptionalSelection accepts the same selector grammar as [defaults].
func ParseOptionalSelection(names []string) (OptionalSelection, error) {
	if len(names) == 0 {
		return OptionalSelection{Mode: OptionalNone}, nil
	}
	if len(names) == 1 && names[0] == "*" {
		return OptionalSelection{Mode: OptionalAll}, nil
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "*" || name == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, "{}") || seen[name] {
			return OptionalSelection{}, fmt.Errorf("invalid optional dependency selector %q (use literal unique names or '*' alone)", name)
		}
		seen[name] = true
	}
	return OptionalSelection{Mode: OptionalSelected, Names: append([]string(nil), names...)}, nil
}

func (s OptionalSelection) selectors() []string {
	switch s.Mode {
	case OptionalAll:
		return []string{"*"}
	case OptionalSelected:
		return append([]string(nil), s.Names...)
	default:
		return []string{}
	}
}

// resolveOptionalSelection is independent of ordinary field precedence:
// an operator's explicit manifest choice wins over the shared project.
func resolveOptionalSelection(project, manifest *Schema, override *OptionalSelection) OptionalSelection {
	if override != nil {
		return *override
	}
	source := project
	if manifest != nil && manifest.defaultsPresence["OptionalDependencies"] {
		source = manifest
	}
	if source == nil {
		return OptionalSelection{}
	}
	selection, _ := ParseOptionalSelection(source.Defaults.OptionalDependencies) // parsed layers already validated
	return selection
}

func applyOptionalSelection(schema *Schema, selection OptionalSelection) {
	schema.Defaults.OptionalDependencies = selection.selectors()
	selectOptionalDependencies(schema.Tools, schema.Defaults.OptionalDependencies)
}

// OptionalSelectionError identifies an explicit CLI selector that is unused
// by the resolved declarations. Manifest selections may span many projects.
type OptionalSelectionError struct{ Name string }

func (e *OptionalSelectionError) Error() string {
	return fmt.Sprintf("unknown optional dependency %q", e.Name)
}

func validateExplicitOptionalSelection(schema *Schema, selection *OptionalSelection) error {
	if selection == nil || selection.Mode != OptionalSelected {
		return nil
	}
	declared := make(map[string]bool)
	for _, tool := range schema.Tools {
		for _, name := range tool.OptionalRequires {
			declared[name] = true
		}
	}
	for _, name := range selection.Names {
		if !declared[name] {
			return &OptionalSelectionError{Name: name}
		}
	}
	return nil
}
