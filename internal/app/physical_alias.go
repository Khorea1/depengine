package app

import (
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/state"
)

// sharedPackageTargetBlockers identifies *declared* collisions among tracked
// tools. The same adapter kind and exact package specifier can refer to one
// mutable host resource even when the tools have different logical names or
// provenance (managed vs. observed). This is a conservative removal/upgrade
// gate, NOT a complete physical-identity or cross-manager ownership model.
//
// In particular, differing method kinds, alternate package names, PATH/bin
// collisions and missing/legacy package metadata remain unproven, not disjoint.
func sharedPackageTargetBlockers(tools map[string]state.ToolState, name string) []string {
	target, exists := tools[name]
	if !exists {
		return nil
	}
	kind, pkg := trackedPackageTarget(target)
	if kind == "" || pkg == "" {
		return nil
	}
	var blockers []string
	for otherName, other := range tools {
		if otherName == name {
			continue
		}
		otherKind, otherPkg := trackedPackageTarget(other)
		if kind == otherKind && pkg == otherPkg {
			blockers = append(blockers, otherName)
		}
	}
	sort.Strings(blockers)
	return blockers
}

func trackedPackageTarget(ts state.ToolState) (kind, pkg string) {
	kind = strings.TrimSpace(ts.MethodKind)
	if kind == "" {
		kind = strings.TrimSpace(ts.Method)
	}
	// A config key is a collision hint, not proof of physical ownership.
	if ts.Config != nil {
		if value, ok := ts.Config["pkg"].(string); ok {
			pkg = strings.TrimSpace(value)
		}
	}
	return kind, pkg
}
