package app

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestFilterToolsPreservesRequiredDependencies(t *testing.T) {
	tools := map[string]*config.Tool{
		"app":    {Name: "app", Requires: []string{"global"}, Methods: []*config.MethodCandidate{{Kind: "native", Requires: []string{"lazy"}}}},
		"global": {Name: "global", DependencyOnly: true},
		"lazy":   {Name: "lazy", DependencyOnly: true},
		"other":  {Name: "other"},
	}
	got := filterTools(tools, "app", "global,lazy", "")
	for _, name := range []string{"app", "global", "lazy"} {
		if got[name] == nil {
			t.Errorf("required tool %q was filtered out", name)
		}
	}
	if got["other"] != nil {
		t.Fatal("unrelated root was retained")
	}
}

func TestFilterToolsAllowsOnlyDependencyOnly(t *testing.T) {
	tools := map[string]*config.Tool{"helper": {Name: "helper", DependencyOnly: true}}
	got := filterTools(tools, "helper", "", "")
	if got["helper"] == nil || got["helper"].DependencyOnly {
		t.Fatal("--only did not promote dependency_only tool to a root")
	}
}

// Comma-separated --profile values are a union, with trimming, case folding
// and duplicates ignored.
func TestFilterToolsProfileListIsUnion(t *testing.T) {
	tools := map[string]*config.Tool{
		"zsh":   {Name: "zsh", Tags: []string{"minimal", "shell"}},
		"nvim":  {Name: "nvim", Tags: []string{"desktop"}},
		"bat":   {Name: "bat", Tags: []string{"shell"}, Requires: []string{"zsh"}},
		"other": {Name: "other", Tags: []string{"server"}},
	}
	got := filterTools(tools, "", "", " minimal , DESKTOP,minimal ")
	for _, name := range []string{"zsh", "nvim"} {
		if got[name] == nil {
			t.Errorf("--profile union dropped %q", name)
		}
	}
	for _, name := range []string{"bat", "other"} {
		if got[name] != nil {
			t.Errorf("--profile union retained unrelated %q", name)
		}
	}
}
