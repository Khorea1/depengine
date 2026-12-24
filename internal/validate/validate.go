// Package validate implements structural, semantic, and environmental
// validation for depengine schema.toml files. It complements the basic
// method-kind checks in internal/config.Validate with field-level scrutiny:
// required fields per method, placeholder validity, dependency cycles,
// dangling references, URL correctness, and environment readiness.
package validate

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// ErrorCode is a stable identifier for a class of validation findings.
type ErrorCode string

const (
	// Errors (hard — schema is unusable).
	ErrRequiredField     ErrorCode = "E_REQUIRED_FIELD"
	ErrDanglingRef       ErrorCode = "E_DANGLING_REF"
	ErrCycle             ErrorCode = "E_CYCLE"
	ErrMalformedURL      ErrorCode = "E_MALFORMED_URL"
	ErrInvalidValue      ErrorCode = "E_INVALID_VALUE"
	ErrInvalidChecksum   ErrorCode = "E_INVALID_CHECKSUM"
	ErrUnsafePackageName ErrorCode = "E_UNSAFE_PACKAGE_NAME"
	// ErrDupeTool is produced by internal/config.SchemaCodeError when a tool is
	// redeclared (simple list + inline table). It is emitted before
	// ValidateSchema runs, so it surfaces via schema parse error handling
	// rather than as a ValidationError.
	ErrDupeTool ErrorCode = "E_DUPE_TOOL"
	// ErrToolNotFound is emitted by the CLI when a command names a tool the
	// effective schema does not declare. It is a usage error (exit 2), not a
	// failed desired-state check (exit 1).
	ErrToolNotFound ErrorCode = "E_TOOL_NOT_FOUND"
	// ErrSchemaNotFound is emitted by the CLI when a schema-consuming command
	// cannot find the declared schema file. It is not a schema finding, but it
	// shares the error envelope so every --json consumer parses one shape.
	ErrSchemaNotFound ErrorCode = "E_SCHEMA_NOT_FOUND"

	// Warnings (soft — schema may still work).
	WarnUnknownPlaceholder  ErrorCode = "W_UNKNOWN_PLACEHOLDER"
	WarnUnknownWhenKey      ErrorCode = "W_UNKNOWN_WHEN_KEY"
	WarnUnknownDistroFamily ErrorCode = "W_UNKNOWN_DISTRO_FAMILY"
	WarnAutoChecksum        ErrorCode = "W_AUTO_CHECKSUM"
	WarnEnvMissing          ErrorCode = "W_ENV_MISSING"
	WarnInertTool           ErrorCode = "W_INERT_TOOL"
	WarnAmbiguousCondition  ErrorCode = "W_AMBIGUOUS_CONDITION"
)

// ValidationError represents a single validation finding.
type ValidationError struct {
	Code    ErrorCode `json:"code"`
	Field   string    `json:"field"`
	Message string    `json:"message"`
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("[%s] %s: %s", e.Code, e.Field, e.Message)
}

// IsError returns true when the finding is a hard error.
func (e ValidationError) IsError() bool {
	return strings.HasPrefix(string(e.Code), "E_")
}

// Result holds all validation findings.
type Result struct {
	Errors   []ValidationError `json:"errors"`
	Warnings []ValidationError `json:"warnings"`
}

// Add classifies a finding by its code prefix and appends to the right slice.
func (r *Result) Add(e ValidationError) {
	e = redactValidationError(e)
	if e.IsError() {
		r.Errors = append(r.Errors, e)
	} else {
		r.Warnings = append(r.Warnings, e)
	}
}

// Merge absorbs findings from another result while preserving their existing
// error/warning classification.
func (r *Result) Merge(other *Result) {
	for _, e := range other.Errors {
		r.Errors = append(r.Errors, redactValidationError(e))
	}
	for _, warning := range other.Warnings {
		r.Warnings = append(r.Warnings, redactValidationError(warning))
	}
}

func redactValidationError(e ValidationError) ValidationError {
	// Validation findings are user-facing and JSON-serializable. Treat storage
	// as the final display boundary so a lower-level parser error cannot persist
	// literal credentials even if an individual validator forgets to redact it.
	e.Message = run.RedactSensitiveText(e.Message)
	return e
}

// HasErrors reports whether any hard errors were found.
func (r *Result) HasErrors() bool {
	return len(r.Errors) > 0
}

// All returns every finding (warnings first, then errors).
func (r *Result) All() []ValidationError {
	out := make([]ValidationError, 0, len(r.Warnings)+len(r.Errors))
	out = append(out, r.Warnings...)
	out = append(out, r.Errors...)
	return out
}

// sort orders findings by location so output is stable across runs; the
// individual checks iterate maps and would otherwise reorder every run.
func (r *Result) sort() {
	for _, list := range [][]ValidationError{r.Errors, r.Warnings} {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.Field != b.Field {
				return a.Field < b.Field
			}
			if a.Code != b.Code {
				return a.Code < b.Code
			}
			return a.Message < b.Message
		})
	}
}

// knownPlaceholderLookup is built once from config.KnownPlaceholders(),
// the single source of truth for permitted {name} tokens.
var knownPlaceholderLookup = buildPlaceholderLookup()

func buildPlaceholderLookup() map[string]bool {
	names := config.KnownPlaceholders()
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// knownDistroFamilies is derived from platform's canonical family vocabulary,
// the same source used by runtime family matching.
var knownDistroFamilies = buildKnownDistroFamilies()

func buildKnownDistroFamilies() map[string]bool {
	families := platform.KnownFamilies()
	out := make(map[string]bool, len(families))
	for _, family := range families {
		out[platform.NormalizeFamily(family)] = true
	}
	return out
}

// fieldPath builds a dotted path string for a tool and method.
// Pass methodIdx = -1 for tool-level fields (no method index).
func fieldPath(toolName string, methodIdx int, field string) string {
	if methodIdx < 0 {
		if field == "" {
			return fmt.Sprintf("tools.%s", toolName)
		}
		return fmt.Sprintf("tools.%s.%s", toolName, field)
	}
	if field == "" {
		return fmt.Sprintf("tools.%s.methods[%d]", toolName, methodIdx)
	}
	return fmt.Sprintf("tools.%s.methods[%d].%s", toolName, methodIdx, field)
}

// truncateStr truncates a string for display in error messages.
func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

// validatePackageName checks that a package name does not start with '-'
// (which would be interpreted as a flag by most package managers) and only
// contains characters valid across all supported package managers.
// Empty string is allowed (no package name = no substitution needed).
func validatePackageName(name string) *ValidationError {
	if name == "" {
		return nil
	}
	// Must start with alphanumeric (no leading dash = no flag injection).
	// Allowed chars: alphanumeric, dots, hyphens, underscores, plus,
	// at-signs, colons, and forward slashes. This covers:
	//   - apt/deb:       libfoo-dev, python3.11, g++, sgml-base
	//   - pacman:        cat/pkg, lib32-alsa, mingw-w64-x86_64-pkg
	//   - dnf/rpm:       python3-devel, gcc-c++
	//   - apk:           alpine-sdk, python3@edge
	//   - brew:          gcc@latest, user/repo
	//   - winget:        Microsoft.VCRedist, nodejs:20/current
	if matched, _ := regexp.MatchString(`^[a-zA-Z0-9][a-zA-Z0-9._+@:/:-]*$`, name); !matched {
		return &ValidationError{
			Code:    ErrUnsafePackageName,
			Field:   "pkg",
			Message: fmt.Sprintf("unsafe package name %q: must start with alphanumeric character and contain only [a-zA-Z0-9._+@:/:-]", truncateStr(name, 80)),
		}
	}
	return nil
}

// validateMethodPackageName additionally accepts npm-style scoped packages and
// aliases for registry-backed JavaScript package managers.
func validateMethodPackageName(name, kind string) *ValidationError {
	npmMethod := kind == "npm" || kind == "pnpm" || kind == "bun" || kind == "yarn" || kind == "yarn-berry"
	if strings.Contains(name, "@npm:") {
		if npmMethod && validNPMInstallSpec(name) {
			return nil
		}
		return &ValidationError{Code: ErrUnsafePackageName, Field: "pkg", Message: fmt.Sprintf("unsafe package name %q", truncateStr(name, 80))}
	}
	if npmMethod && validNPMInstallSpec(name) {
		return nil
	}
	return validatePackageName(name)
}

func validNPMInstallSpec(name string) bool {
	if alias, target, ok := strings.Cut(name, "@npm:"); ok {
		return validNPMNamePart(alias) && validNPMPackageName(target)
	}
	return validNPMPackageName(name)
}

var npmNamePart = regexp.MustCompile("^[a-z0-9][a-z0-9._-]*$")

func validNPMPackageName(name string) bool {
	if strings.HasPrefix(name, "@") {
		scope, packageName, ok := strings.Cut(strings.TrimPrefix(name, "@"), "/")
		return ok && !strings.Contains(packageName, "/") && validNPMNamePart(scope) && validNPMNamePart(packageName)
	}
	return validNPMNamePart(name)
}

func validNPMNamePart(name string) bool {
	return npmNamePart.MatchString(name)
}

// validatePackageNames checks every method candidate's pkg and pkg_overrides
// fields for safe package naming.
func validatePackageNames(s *config.Schema) *Result {
	r := &Result{}
	for toolName, tool := range s.Tools {
		for i, method := range tool.Methods {
			validateMethodPackageDecl(toolName, i, method, r)
			validatePackageOverrides(toolName, i, method, r)
		}
	}
	return r
}

func validateMethodPackageDecl(toolName string, i int, method *config.MethodCandidate, r *Result) {
	pkg, ok := method.Config["pkg"]
	if !ok {
		// B0 sentinel (dep-1a5): a go strategy without pkg has no
		// module path to install and none can be completed from the
		// tool name, unlike package-manager kinds.
		if method.Kind == "go" {
			r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, i, "pkg"), Message: fmt.Sprintf("go method for tool %q requires a pkg field (module path)", toolName)})
		}
		return
	}
	pkgStr, ok := pkg.(string)
	if !ok {
		return
	}
	if verr := validateMethodPackageName(pkgStr, method.Kind); verr != nil {
		verr.Field = fieldPath(toolName, i, "pkg")
		r.Add(*verr)
	}
}

func validatePackageOverrides(toolName string, i int, method *config.MethodCandidate, r *Result) {
	overrides, ok := method.Config["pkg_overrides"]
	if !ok {
		return
	}
	overrideMap, ok := overrides.(map[string]any)
	if !ok {
		return
	}
	// B0 sentinels (dep-1a5): an empty pkg_overrides map as the only
	// target names no package on any host, and an unknown manager key
	// (typo, or a clan name like arch/debian) never matches a host, so
	// the override silently never applies. Both fail on every host,
	// not just the current one.
	if len(overrideMap) == 0 {
		if pkg, ok := method.Config["pkg"].(string); !ok || pkg == "" {
			r.Add(ValidationError{Code: ErrRequiredField, Field: fieldPath(toolName, i, "pkg_overrides"), Message: fmt.Sprintf("%s method for tool %q: empty pkg_overrides with no pkg names no package", method.Kind, toolName)})
		}
		return
	}
	for manager, pkg := range overrideMap {
		if !native.IsPkgOverrideManagerName(manager) {
			r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "pkg_overrides."+manager), Message: fmt.Sprintf("unknown native manager %q in pkg_overrides for tool %q (keys are manager names like apt/pacman, not clan names)", manager, toolName)})
			continue
		}
		pkgStr, ok := pkg.(string)
		if !ok {
			continue
		}
		if verr := validateMethodPackageName(pkgStr, manager); verr != nil {
			verr.Field = fieldPath(toolName, i, "pkg_overrides."+manager)
			r.Add(*verr)
		}
	}
}

// withoutDanglingCycleDependencies retains only graph edges that can participate
// in a cycle. Missing references are reported separately and must not suppress
// cycle findings for otherwise valid dependencies.
func withoutDanglingCycleDependencies(s *config.Schema) *config.Schema {
	copySchema := *s
	copySchema.Tools = make(map[string]*config.Tool, len(s.Tools))
	for name, tool := range s.Tools {
		copyTool := tool.WithGraphDependencies(filterExistingDependencies(tool.GraphDependencies(), s.Tools))
		copyTool.Methods = append([]*config.MethodCandidate(nil), tool.Methods...)
		for i, method := range tool.Methods {
			copyMethod := *method
			copyMethod.Requires = filterExistingDependencies(method.Requires, s.Tools)
			copyTool.Methods[i] = &copyMethod
		}
		copySchema.Tools[name] = copyTool
	}
	return &copySchema
}

func filterExistingDependencies(dependencies []string, tools map[string]*config.Tool) []string {
	filtered := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		if _, exists := tools[dependency]; exists {
			filtered = append(filtered, dependency)
		}
	}
	return filtered
}

// ValidateSchema runs structural and semantic validation on a parsed schema,
// including method-kind checks when knownKinds is non-nil (callers that want
// adapter registration verification pass exec.RegisteredKinds(); tests that
// only check field-level validation pass nil).
func ValidateSchema(s *config.Schema, knownKinds []string) *Result {
	r := &Result{}

	// Method-kind validation (delegated from config.Validate).
	if knownKinds != nil {
		warnings, verr := config.Validate(s, knownKinds)
		if verr != nil {
			r.Add(ValidationError{
				Code:    ErrInvalidValue,
				Field:   "tools",
				Message: verr.Error(),
			})
		}
		for _, w := range warnings {
			r.Add(ValidationError{
				Code:    ErrInvalidValue,
				Field:   "tools",
				Message: w,
			})
		}
	}

	// Structural checks.
	r.Merge(validateRequiredFields(s))
	r.Merge(validateWhenDirectives(s))
	r.Merge(validatePlaceholders(s))
	r.Merge(validatePackageNames(s))

	// Semantic checks.
	// Cycle detection and dangling-reference reporting are independent checks.
	// The graph sorter rejects missing nodes before checking for cycles, so give
	// it a copy with unresolved dependency edges removed; the original schema
	// remains available to validateDanglingReferences above.
	r.Merge(validateCycles(withoutDanglingCycleDependencies(s)))
	r.Merge(validateDanglingReferences(s))
	r.Merge(validateMalformedURLs(s))
	r.Merge(validateContainerReferences(s))
	r.Merge(validateUnknownDistroFamily(s))
	r.Merge(validateMethodOrderConflicts(s))
	r.Merge(validateSignatureSecurity(s))

	// Plan checks reuse the shared static planning boundary consumed by the executor.
	r.Merge(validatePlanIntents(s))
	r.sort()
	return r
}
