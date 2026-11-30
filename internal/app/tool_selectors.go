package app

import (
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/log"
)

// profileTags splits a --profile selector into distinct, trimmed,
// case-insensitive tags. Empty segments are ignored, matching --skip.
func profileTags(profile string) []string {
	var tags []string
	seen := make(map[string]bool)
	for _, raw := range strings.Split(profile, ",") {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
	}
	return tags
}

// toolMatchesProfile reports whether any declared tag matches any requested
// tag. Comma-separated --profile values are a union.
func toolMatchesProfile(tool *config.Tool, tags []string) bool {
	for _, tag := range tool.Tags {
		for _, want := range tags {
			if strings.EqualFold(tag, want) {
				return true
			}
		}
	}
	return false
}

// filterTools applies --only, --skip, and --profile filters to the tool map.
func filterTools(tools map[string]*config.Tool, only, skip, profile string) map[string]*config.Tool {
	wantedTags := profileTags(profile)
	skipSet := make(map[string]bool)
	for _, name := range strings.Split(skip, ",") {
		skipSet[strings.TrimSpace(name)] = true
	}
	roots := make(map[string]bool, len(tools))
	for name, tool := range tools {
		if skipSet[name] {
			continue
		}
		if tool.DependencyOnly && only != name {
			continue
		}
		if only != "" && name != only {
			continue
		}
		if profile != "" && !toolMatchesProfile(tool, wantedTags) {
			continue
		}
		roots[name] = true
	}
	filtered := make(map[string]*config.Tool, len(tools))
	queue := make([]string, 0, len(roots))
	for name := range roots {
		queue = append(queue, name)
	}
	visited := map[string]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if visited[name] {
			continue
		}
		visited[name] = true
		if t, ok := tools[name]; ok {
			if only == name && t.DependencyOnly {
				clone := *t
				clone.DependencyOnly = false
				t = &clone
			}
			filtered[name] = t
			queue = append(queue, t.GraphDependencies()...)
			for _, method := range t.Methods {
				queue = append(queue, method.Requires...)
			}
		}
	}
	return filtered
}

// validateToolSelectors rejects --only/--skip/--profile values that match
// nothing in the effective schema. A selector typo used to print "nothing to
// do" and exit 0, which reads as success in CI.
func validateToolSelectors(s *config.Schema, only, skip, profile string) error {
	available := sortedToolNames(s.Tools)
	if only != "" {
		if _, ok := s.Tools[only]; !ok {
			log.Default.Error("--only matched no tool", "value", only, "available", strings.Join(available, ", "))
			return exitWithCode(2)
		}
	}
	for _, name := range strings.Split(skip, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := s.Tools[name]; !ok {
			log.Default.Error("--skip matched no tool", "value", name, "available", strings.Join(available, ", "))
			return exitWithCode(2)
		}
	}
	if profile != "" {
		tags := profileTags(profile)
		if len(tags) == 0 {
			log.Default.Error("--profile needs at least one tag", "value", profile, "available", strings.Join(sortedToolTags(s), ", "))
			return exitWithCode(2)
		}
		for _, tag := range tags {
			if !schemaHasTag(s, tag) {
				log.Default.Error("--profile matched no tool", "value", tag, "available", strings.Join(sortedToolTags(s), ", "))
				return exitWithCode(2)
			}
		}
	}
	return nil
}

// sortedToolNames is the stable tool list shown in selector errors.
func sortedToolNames(tools map[string]*config.Tool) []string {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// schemaHasTag mirrors filterTools' case-insensitive tag matching.
func schemaHasTag(s *config.Schema, tag string) bool {
	for _, tool := range s.Tools {
		for _, candidate := range tool.Tags {
			if strings.EqualFold(candidate, tag) {
				return true
			}
		}
	}
	return false
}

// sortedToolTags is the stable tag list shown when --profile matches nothing.
func sortedToolTags(s *config.Schema) []string {
	seen := make(map[string]bool)
	var tags []string
	for _, tool := range s.Tools {
		for _, tag := range tool.Tags {
			if seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	sort.Strings(tags)
	if len(tags) == 0 {
		return []string{"none declared"}
	}
	return tags
}
