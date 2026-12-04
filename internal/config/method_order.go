package config

import (
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/methodkind"
)

func OrderMethods(methods []*MethodCandidate, order []string) []*MethodCandidate {
	return selectMethods(methods, order, false)
}

// SelectMethods applies a tool's method policy. Selectors match an exact
// candidate label or every candidate of a kind. method_only is exhaustive;
// method_prefer changes priority without removing fallbacks.
func SelectMethods(tool *Tool, defaultOrder []string, nativeManagerName string) []*MethodCandidate {
	var selected []*MethodCandidate
	if tool.CandidateOrderError() != nil {
		return nil
	}
	if tool.hasClosedCandidates {
		for _, identity := range tool.closedCandidates {
			for _, candidate := range tool.Methods {
				if candidate.Kind == identity.kind && candidate.Label == identity.label {
					selected = append(selected, candidate)
					break
				}
			}
		}
	} else {
		order := EffectiveMethodOrder(tool, defaultOrder, nativeManagerName)
		selected = selectMethods(tool.Methods, order, len(tool.MethodOnly) > 0)
	}
	if tool.Version == "" {
		return selected
	}
	for i, candidate := range selected {
		selected[i] = ProjectToolVersion(tool, candidate)
	}
	return selected
}

func selectMethods(methods []*MethodCandidate, selectors []string, exclusive bool) []*MethodCandidate {
	remaining := append([]*MethodCandidate(nil), methods...)
	sort.SliceStable(remaining, func(i, j int) bool {
		return methodName(remaining[i]) < methodName(remaining[j])
	})

	out := make([]*MethodCandidate, 0, len(methods))
	for _, selector := range selectors {
		for i := 0; i < len(remaining); {
			if !methodMatchesSelector(remaining[i], selector) {
				i++
				continue
			}
			out = append(out, remaining[i])
			remaining = append(remaining[:i], remaining[i+1:]...)
		}
	}
	if !exclusive {
		out = append(out, remaining...)
	}
	return out
}

func methodMatchesSelector(method *MethodCandidate, selector string) bool {
	return method.Kind == selector || method.Label != "" && method.Label == selector
}

func methodName(method *MethodCandidate) string {
	if method.Label != "" {
		return method.Label
	}
	return method.Kind
}

// ExpandMethodOrder resolves native manager references in a method_order
// list for the current machine's native manager.
//
// Rules:
//   - If the native manager name (e.g. "apt") appears explicitly in the
//     list, all "native" entries are removed (avoids duplicate attempts).
//   - The native manager name entry is replaced with "native" so it matches
//     the method kind used by schema parsing.
//   - All other entries pass through unchanged.
//   - If nativeManagerName is empty (unknown clan), the order is returned
//     unchanged.
func ExpandMethodOrder(order []string, nativeManagerName string) []string {
	if nativeManagerName == "" {
		return order
	}

	hasExplicitNativeMgr := false
	for _, k := range order {
		if k == nativeManagerName {
			hasExplicitNativeMgr = true
			break
		}
	}

	expanded := make([]string, 0, len(order))
	for _, k := range order {
		switch {
		case k == "native" && hasExplicitNativeMgr:
			// Skip: native manager name has its own explicit entry
		case k == nativeManagerName:
			expanded = append(expanded, "native")
		default:
			expanded = append(expanded, k)
		}
	}
	return expanded
}

// MergeMethodOrder merges a tool-specific method_order with the default
// order. The tool's list forms the prefix; entries from the default not
// already in the tool's list are appended as the remainder.
// toolOrder may be nil (returns defaultOrder unchanged).
func MergeMethodOrder(toolOrder, defaultOrder []string) []string {
	if toolOrder == nil {
		return defaultOrder
	}
	seen := make(map[string]bool, len(toolOrder))
	merged := make([]string, 0, len(defaultOrder))
	for _, k := range toolOrder {
		merged = append(merged, k)
		seen[k] = true
	}
	for _, k := range defaultOrder {
		if !seen[k] {
			merged = append(merged, k)
		}
	}
	return merged
}

// ExpandBuckets replaces bucket names in a method order list with their
// constituent concrete method kinds. Delegates to methodkind.ExpandBuckets.
func ExpandBuckets(order []string) []string {
	return methodkind.ExpandBuckets(order)
}

// EffectiveMethodOrder returns the method order effective for a given tool,
// considering per-tool MethodOnly (exclusive), MethodPrefer (preferred prefix),
// or defaultOrder (fallback).
// When nativeManagerName is a specific distro manager (e.g. "apt", "pacman"),
// native manager references in the order are expanded. Pass empty string or "native"
// to skip expansion (appropriate at schema-parse time).
func EffectiveMethodOrder(tool *Tool, defaultOrder []string, nativeManagerName string) []string {
	needsExpand := nativeManagerName != "" && nativeManagerName != "native"

	// Always expand bucket names in the default order first.
	defaultOrder = ExpandBuckets(defaultOrder)

	// method_only: exclusive list — no remainder from defaults.
	if len(tool.MethodOnly) > 0 {
		toolList := ExpandBuckets(tool.MethodOnly)
		if needsExpand {
			return ExpandMethodOrder(toolList, nativeManagerName)
		}
		return toolList
	}

	// method_prefer: prefix + remainder from defaults.
	if len(tool.MethodPrefer) > 0 {
		toolList := ExpandBuckets(tool.MethodPrefer)
		if needsExpand {
			expDefault := ExpandMethodOrder(defaultOrder, nativeManagerName)
			expTool := ExpandMethodOrder(toolList, nativeManagerName)
			return MergeMethodOrder(expTool, expDefault)
		}
		return MergeMethodOrder(toolList, defaultOrder)
	}

	if needsExpand {
		return ExpandMethodOrder(defaultOrder, nativeManagerName)
	}
	return defaultOrder
}

// ToolVersionCapability reports whether a candidate can represent the exact,
// tool-wide version. It is shared by validation and execution to prevent
// divergent decisions. This is a static eligibility test, not proof that a
// publisher offers that concrete version or that an install will succeed.
func ToolVersionCapability(tool *Tool, candidate *MethodCandidate) (bool, string) {
	if tool == nil || tool.Version == "" {
		return true, ""
	}
	if candidate == nil {
		return false, "no candidate"
	}
	contract, ok := methodkind.Lookup(candidate.Kind)
	if !ok || !contract.Supports(methodkind.CapabilityExactVersion) {
		return false, "missing exact-version capability"
	}
	if _, ok := contract.Fields["version"]; !ok {
		return false, "missing exact-version field"
	}
	if candidate.Kind == "cargo" {
		if _, git := candidate.Config["git"]; git {
			return false, "Cargo Git source cannot guarantee an exact crate version"
		}
	}
	if candidate.Kind == "http" {
		if candidate.Config["version_source"] != "go-json" {
			return false, "HTTP requires version_source = go-json for exact version enforcement"
		}
		// A major.minor selector follows the newest patch in that series;
		// it is not an exact release. go-json uses major.minor.patch.
		parts := strings.Split(tool.Version, ".")
		if len(parts) != 3 {
			return false, "go-json requires an exact major.minor.patch release"
		}
		for _, part := range parts {
			if part == "" {
				return false, "go-json requires an exact major.minor.patch release"
			}
			for _, r := range part {
				if r < '0' || r > '9' {
					return false, "go-json requires an exact major.minor.patch release"
				}
			}
		}
	}
	return true, ""
}

// ProjectToolVersion returns an execution-local candidate that carries the
// tool-wide exact version. It never mutates the source schema, including when
// used by read-only validation or explanation. Unsupported methods remain
// unchanged and are rejected by the executor's capability gate.
func ProjectToolVersion(tool *Tool, candidate *MethodCandidate) *MethodCandidate {
	if tool == nil || tool.Version == "" || candidate == nil {
		return candidate
	}
	if supported, _ := ToolVersionCapability(tool, candidate); !supported {
		return candidate
	}
	if _, ok := candidate.Config["version"]; ok {
		// A conflicting method-local declaration must be rejected, not
		// overridden, even if the caller bypasses normal schema validation.
		return candidate
	}
	projected := cloneMethod(candidate)
	if projected.Config == nil {
		projected.Config = make(map[string]any)
	}
	projected.Config["version"] = tool.Version
	projected.DeclaredCandidate = candidate
	return projected
}
