package validate

import (
	"fmt"
	"os"
	slashpath "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/platform"
)

// validateRequiredFields applies the central methodkind contracts to each
// normalized candidate. Adapter-specific semantic checks stay below.
func validateRequiredFields(s *config.Schema) *Result {
	r := &Result{}
	for toolName, tool := range s.Tools {
		for i, method := range tool.Methods {
			contract, ok := methodkind.Lookup(method.Kind)
			if !ok {
				continue
			}
			validateContractFields(toolName, i, method, contract, r)
			validateUnknownFields(toolName, i, method, contract, r)
			validateMutuallyExclusiveFields(toolName, i, method, contract, r)
			validateContractDependencies(toolName, i, method, contract, r)
			validateMethodSpecificFields(toolName, i, method, contract, r)
		}
	}
	return r
}

// validateContractFields checks declared fields in sorted order: presence,
// type, non-empty, and enum membership.
func validateContractFields(toolName string, index int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	keys := make([]string, 0, len(contract.Fields))
	for key := range contract.Fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field := contract.Fields[key]
		value, present := method.Config[key]
		if !present {
			if field.Required {
				r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("%s method for tool %q requires a %s field", contract.Kind, toolName, key)})
			}
			continue
		}
		if !methodFieldTypeMatches(value, field.Type) {
			r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("%s must be %s, got %T", key, fieldTypeDescription(field.Type), value)})
			continue
		}
		if field.NonEmpty {
			if value, ok := value.(string); ok && value == "" {
				r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("%s method for tool %q: %s must not be empty", contract.Kind, toolName, key)})
			}
		}
		if len(field.Enum) > 0 {
			value, _ := value.(string)
			if !containsString(field.Enum, value) {
				r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("%s method %s must be one of %q, got %q", contract.Kind, key, field.Enum, value)})
			}
		}
	}
}

func validateUnknownFields(toolName string, index int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	keys := make([]string, 0, len(method.Config))
	for key := range method.Config {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if strings.HasPrefix(key, "_") {
			continue
		}
		if _, ok := contract.Fields[key]; !ok {
			r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("field %s is not supported by method kind %s", key, contract.Kind)})
		}
	}
}

func validateMutuallyExclusiveFields(toolName string, index int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	for _, group := range contract.MutuallyExclusive {
		var present []string
		for _, key := range group {
			if _, ok := method.Config[key]; ok {
				present = append(present, key)
			}
		}
		if len(present) > 1 {
			r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, index, present[0]), Message: fmt.Sprintf("%s method for tool %q sets mutually exclusive fields %s", contract.Kind, toolName, strings.Join(present, " and "))})
		}
	}
}

func validateContractDependencies(toolName string, index int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	for key, required := range contract.Requires {
		if _, configured := method.Config[key]; !configured {
			continue
		}
		for _, dependency := range required {
			if _, ok := method.Config[dependency]; !ok {
				r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, index, key), Message: fmt.Sprintf("%s method for tool %q: %s requires %s", contract.Kind, toolName, key, dependency)})
			}
		}
	}
}

// validateMethodSpecificFields covers rules whose field name is shared across
// contracts but whose meaning requires dedicated validation.
func validateMethodSpecificFields(toolName string, index int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	validateSourceAlternatives(toolName, index, method, contract, r)
	if strip, ok := method.Config["strip_components"].(int64); ok && strip < 0 {
		r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, index, "strip_components"), Message: "strip_components must be non-negative"})
	}
	if _, ok := contract.Fields["managed_paths"]; ok {
		validateManagedPaths(toolName, index, method.Config["managed_paths"], r)
	}
	if _, ok := contract.Fields["depth"]; ok {
		validateGitDepth(toolName, index, method.Config["depth"], r)
	}
	validateChecksum(toolName, index, method, contract, r)
}

func validateSourceAlternatives(toolName string, methodIdx int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	if len(contract.SourceAlternatives) == 0 {
		return
	}
	active, complete := 0, 0
	for _, alternative := range contract.SourceAlternatives {
		present := 0
		for _, field := range alternative {
			if _, ok := method.Config[field]; ok {
				present++
			}
		}
		if present > 0 {
			active++
		}
		if present == len(alternative) {
			complete++
		}
	}
	if active == 1 && complete == 1 {
		return
	}
	field := "artifact"
	if active == 0 && len(contract.SourceAlternatives) > 1 {
		field = contract.SourceAlternatives[0][0]
	}
	r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, methodIdx, field), Message: fmt.Sprintf("%s method for tool %q requires exactly one of %s", contract.Kind, toolName, formatAlternatives(contract.SourceAlternatives))})
}

func formatAlternatives(alternatives [][]string) string {
	formatted := make([]string, len(alternatives))
	for i, alternative := range alternatives {
		formatted[i] = strings.Join(alternative, "+")
	}
	return strings.Join(formatted, " or ")
}

func validateManagedPaths(tool string, index int, raw any, result *Result) {
	values, ok := raw.([]any)
	if !ok {
		return
	}
	home, _ := os.UserHomeDir()
	shared := map[string]bool{"/": true, "/bin": true, "/sbin": true, "/usr": true, "/usr/bin": true, "/usr/local": true, "/usr/local/bin": true, "/opt": true}
	for _, rawPath := range values {
		path, ok := rawPath.(string)
		if !ok {
			continue
		}
		path = config.ExpandHomeDir(path)
		absolute := filepath.IsAbs(path)
		if os.PathSeparator == '\\' && strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") {
			path = slashpath.Clean(path)
			absolute = true
		} else {
			path = filepath.Clean(path)
		}
		if !absolute || path == "/" || path == filepath.Dir(path) || path == filepath.Clean(home) || shared[path] {
			result.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(tool, index, "managed_paths"), Message: fmt.Sprintf("unsafe managed path %q: expected an absolute, exact owned target", path)})
		}
	}
}

func methodFieldTypeMatches(value any, fieldType methodkind.FieldType) bool {
	switch fieldType {
	case methodkind.String:
		_, ok := value.(string)
		return ok
	case methodkind.Boolean:
		_, ok := value.(bool)
		return ok
	case methodkind.Integer:
		_, ok := value.(int64)
		return ok
	case methodkind.IntegerOrString:
		switch value := value.(type) {
		case int, int64:
			return true
		case string:
			_, err := strconv.Atoi(value)
			return err == nil
		}
	case methodkind.StringMap:
		values, ok := value.(map[string]any)
		if !ok {
			return false
		}
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return false
			}
		}
		return true
	case methodkind.StringList:
		values, ok := value.([]any)
		if !ok {
			return false
		}
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return false
			}
		}
		return true
	case methodkind.StringStringMap:
		values, ok := value.(map[string]any)
		if !ok {
			return false
		}
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return false
			}
		}
		return true
	case methodkind.Command:
		return commandTypeMatches(value)
	}
	return false
}

func commandTypeMatches(value any) bool {
	if command, ok := value.(string); ok {
		return command != ""
	}
	if commands, ok := value.([]any); ok {
		if len(commands) == 0 {
			return false
		}
		for _, command := range commands {
			if !commandTableTypeMatches(command) {
				return false
			}
		}
		return true
	}
	return commandTableTypeMatches(value)
}

func commandTableTypeMatches(value any) bool {
	table, ok := value.(map[string]any)
	if !ok || len(table) != 1 {
		return false
	}
	run, ok := table["run"].([]any)
	if !ok || len(run) == 0 {
		return false
	}
	for _, arg := range run {
		if _, ok := arg.(string); !ok {
			return false
		}
	}
	executable, _ := run[0].(string)
	return executable != ""
}

func fieldTypeDescription(fieldType methodkind.FieldType) string {
	switch fieldType {
	case methodkind.String:
		return "a string"
	case methodkind.Boolean:
		return "a boolean"
	case methodkind.Integer:
		return "an integer"
	case methodkind.IntegerOrString:
		return "an integer or numeric string"
	case methodkind.StringMap:
		return "a table of strings"
	case methodkind.Command:
		return "a string, command table, or command table list"
	default:
		return string(fieldType)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func validateGitDepth(toolName string, methodIdx int, raw any, r *Result) {
	if raw == nil {
		return
	}
	valid := false
	switch value := raw.(type) {
	case int64:
		valid = value >= 0
	case string:
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			valid = parsed >= 0
		}
	}
	if !valid {
		r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, methodIdx, "depth"), Message: "git depth must be a non-negative integer"})
	}
}

func validateChecksum(toolName string, methodIdx int, method *config.MethodCandidate, contract *methodkind.Contract, r *Result) {
	if _, supported := contract.Fields["checksum"]; !supported {
		return
	}
	checksum, ok := method.Config["checksum"].(string)
	if !ok || checksum == "" {
		return
	}
	if err := contract.ValidateChecksum(checksum); err != nil {
		r.Add(ValidationError{Code: ErrInvalidChecksum, Field: fieldPath(toolName, methodIdx, "checksum"), Message: err.Error()})
		return
	}
	if strings.HasSuffix(checksum, ":auto") {
		if signatureURL, _ := method.Config["signature_url"].(string); signatureURL != "" {
			if signingKey, _ := method.Config["signing_key"].(string); signingKey != "" {
				return // The checksum sidecar is authenticated by its configured signature.
			}
		}
		source := "an inferred sidecar"
		if sidecar, ok := method.Config["checksum_url"].(string); ok && sidecar != "" {
			source = "the configured sidecar"
		}
		message := fmt.Sprintf("checksum %q resolves from %s at install time; this checks artifact integrity but does not independently authenticate the hash source", checksum, source)
		r.Add(ValidationError{Code: WarnAutoChecksum, Field: fieldPath(toolName, methodIdx, "checksum"), Message: message})
	}
}

// validateWhenDirectives checks that when clauses only use known keys.
// If When is non-nil but IsZero() is true, the parser didn't recognize any keys.
func validateWhenDirectives(s *config.Schema) *Result {
	r := &Result{}

	for toolName, tool := range s.Tools {
		for i, mc := range tool.Methods {
			if mc.When == nil {
				continue
			}

			// If When is non-nil but all fields are zero, it means the
			// when clause had keys the parser didn't recognize.
			if mc.When.IsZero() {
				r.Add(ValidationError{
					Code:    WarnUnknownWhenKey,
					Field:   fieldPath(toolName, i, "when"),
					Message: fmt.Sprintf("tool %q has an empty when clause — possible unrecognized key(s)", toolName),
				})
				continue
			}
			if message := ambiguousConditionMessage(mc.When); message != "" {
				r.Add(ValidationError{
					Code:    WarnAmbiguousCondition,
					Field:   fieldPath(toolName, i, "when"),
					Message: message,
				})
			}
		}
	}

	return r
}

// ambiguousConditionMessage flags conditions that cannot mean what they look
// like: exact matches written as ranges, libc values carrying a version, and
// inverted min/max pairs.
func ambiguousConditionMessage(c *config.Condition) string {
	if c == nil {
		return ""
	}
	for _, kernel := range c.Kernel {
		if strings.ContainsAny(kernel, "*<>=~") {
			return fmt.Sprintf("kernel %q is matched exactly; use kernel_min/kernel_max for a range", kernel)
		}
	}
	for _, libc := range c.Libc {
		if strings.IndexFunc(libc, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsSpace(r) }) >= 0 {
			return fmt.Sprintf("libc %q includes a version; detection reports only the family token (for example \"glibc\"), so this never matches", libc)
		}
	}
	for _, version := range c.DistroVersion {
		if strings.ContainsAny(version, "*<>=~") {
			return fmt.Sprintf("distro_version %q is matched exactly; use distro_version_min/distro_version_max for a range", version)
		}
	}
	if c.KernelMin != "" && c.KernelMax != "" && platform.CompareVersion(c.KernelMin, c.KernelMax) > 0 {
		return fmt.Sprintf("kernel_min %q is greater than kernel_max %q", c.KernelMin, c.KernelMax)
	}
	if c.DistroVersionMin != "" && c.DistroVersionMax != "" && platform.CompareVersion(c.DistroVersionMin, c.DistroVersionMax) > 0 {
		return fmt.Sprintf("distro_version_min %q is greater than distro_version_max %q", c.DistroVersionMin, c.DistroVersionMax)
	}
	return ""
}

// validatePlaceholders scans every string leaf in the schema (tool names,
// method config values, postinstall, requires) and flags {name} tokens
// that are not in the known set.
func validatePlaceholders(s *config.Schema) *Result {
	r := &Result{}

	for toolName, tool := range s.Tools {
		// Check requires entries.
		for _, dep := range tool.Requires {
			scanPlaceholders(dep, fieldPath(toolName, -1, "requires"), r)
		}

		for _, set := range []struct {
			name  string
			hooks []config.Hook
		}{{"pre_install", tool.PreInstall}, {"post_install", tool.PostInstall}} {
			for _, hook := range set.hooks {
				for _, arg := range hook.Run {
					scanPlaceholders(arg, fieldPath(toolName, -1, set.name), r)
				}
			}
		}

		// Check method configs.
		for i, mc := range tool.Methods {
			for key, val := range mc.Config {
				strVal, ok := val.(string)
				if !ok || strVal == "" {
					continue
				}
				field := fieldPath(toolName, i, key)
				if key != "asset" {
					for _, token := range []string{"version", "arch_any", "os_any"} {
						if strings.Contains(strVal, "{"+token+"}") {
							r.Add(ValidationError{Code: WarnUnknownPlaceholder, Field: field, Message: fmt.Sprintf("placeholder {%s} is only valid in a repo+asset pattern", token)})
						}
					}
				}
				scanPlaceholders(strVal, field, r)
			}
		}
	}

	return r
}

// scanPlaceholders extracts {name} tokens from s and flags unknown ones.
func scanPlaceholders(s, field string, r *Result) {
	matches := config.PlaceholderRe.FindAllStringSubmatch(s, -1)
	for _, m := range matches {
		name := m[1] // captured group
		if !knownPlaceholderLookup[name] {
			r.Add(ValidationError{
				Code:    WarnUnknownPlaceholder,
				Field:   field,
				Message: fmt.Sprintf("unknown placeholder {%s} in %q", name, truncateStr(s, 80)),
			})
		}
	}
}

// validateMethodOrderConflicts checks that no tool has both method_prefer
// and method_only set simultaneously.
func validateMethodOrderConflicts(s *config.Schema) *Result {
	r := &Result{}
	for name, tool := range s.Tools {
		if len(tool.MethodPrefer) > 0 && len(tool.MethodOnly) > 0 {
			r.Add(ValidationError{
				Code:    ErrInvalidValue,
				Field:   fmt.Sprintf("tools.%s", name),
				Message: fmt.Sprintf("method_prefer and method_only cannot both be set on tool %q", name),
			})
		}
	}
	return r
}
