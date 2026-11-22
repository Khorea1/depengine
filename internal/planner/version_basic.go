package planner

import (
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"strings"
)

func digestIntent(cfg map[string]any, _ *methodkind.Contract) *plan.VersionIntent {
	if value := stringValue(cfg, "digest"); value != "" {
		return &plan.VersionIntent{Mode: plan.VersionDigest, Value: value}
	}
	return nil
}

func tagIntent(cfg map[string]any, contract *methodkind.Contract) *plan.VersionIntent {
	value := stringValue(cfg, "tag")
	if value == "" {
		return nil
	}
	// Mutable image tags are a distinct mode; everywhere else a tag pins a
	// revision, which the capability boundary rejects for methods without it.
	if contract.Supports(methodkind.CapabilityMutableTag) {
		return &plan.VersionIntent{Mode: plan.VersionContainerTag, Value: value}
	}
	return &plan.VersionIntent{Mode: plan.VersionGitTag, Value: value}
}

func exactVersionIntent(cfg map[string]any, _ *methodkind.Contract) *plan.VersionIntent {
	if value := stringValue(cfg, "version"); value != "" {
		if stringValue(cfg, "version_source") == "go-json" {
			if value == "latest" {
				return &plan.VersionIntent{Mode: plan.VersionLatest}
			}
			if isGoMinorSelector(value) {
				return &plan.VersionIntent{Mode: plan.VersionConstraint, Value: value}
			}
		}
		return &plan.VersionIntent{Mode: plan.VersionExact, Value: value}
	}
	return nil
}

// isGoMinorSelector represents a moving patch line (e.g. "1.27").
func isGoMinorSelector(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}
