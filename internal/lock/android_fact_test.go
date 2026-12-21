package lock

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
)

func TestAndroidLegacyEvidence(t *testing.T) {
	doc, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{universalTestPlan()})
	if err != nil {
		t.Fatal(err)
	}
	old, err := NewUniversal(doc, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "depengine.lock")
	if err := Save(path, old); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded == nil {
		t.Fatalf("legacy v2 read: %v", err)
	}
	tool := &config.Tool{Name: "tool"}
	s := &config.Schema{Tools: map[string]*config.Tool{"tool": tool}}
	if err := loaded.ValidateAndroid(s, &platform.Facts{}); err != nil {
		t.Fatal(err)
	}
	tool.RequiresWhen = map[string]*config.Condition{"dep": {IsAndroid: new(false)}}
	if err := loaded.ValidateAndroid(s, &platform.Facts{}); err == nil || !strings.Contains(err.Error(), "unrecorded") {
		t.Fatalf("missing evidence: %v", err)
	}
	tool.RequiresWhen = nil
	tool.Methods = []*config.MethodCandidate{{Distributions: []config.Distribution{{When: &config.Condition{IsAndroid: new(true)}}}}}
	loaded.AndroidFacts = SnapshotAndroid(s, &platform.Facts{IsAndroid: new(true)})
	if loaded.AndroidFacts["tool"] != "true" {
		t.Fatal("lost distribution guard")
	}
	if err := loaded.ValidateAndroid(s, &platform.Facts{IsAndroid: new(false)}); err == nil {
		t.Fatal("accepted changed evidence")
	}
}

func TestAndroidHookGuardsRecorded(t *testing.T) {
	guard := &config.Condition{IsAndroid: new(false)}
	hook := []config.Hook{{Run: []string{"true"}, When: guard}}
	for name, tool := range map[string]*config.Tool{
		"tool pre":    {Name: "tool", PreInstall: hook},
		"tool post":   {Name: "tool", PostInstall: hook},
		"method pre":  {Name: "tool", Methods: []*config.MethodCandidate{{Kind: "http", PreInstall: hook}}},
		"method post": {Name: "tool", Methods: []*config.MethodCandidate{{Kind: "http", PostInstall: hook}}},
		"unguarded":   {Name: "tool", PreInstall: []config.Hook{{Run: []string{"true"}}}},
		"other guard": {Name: "tool", PostInstall: []config.Hook{{Run: []string{"true"}, When: &config.Condition{OS: []string{"linux"}}}}},
	} {
		s := &config.Schema{Tools: map[string]*config.Tool{"tool": tool}}
		got := SnapshotAndroid(s, &platform.Facts{})["tool"]
		want := "unknown"
		if name == "unguarded" || name == "other guard" {
			want = ""
		}
		if got != want {
			t.Fatalf("%s: snapshot %q, want %q", name, got, want)
		}
	}
}

func TestAndroidEvidenceTransitions(t *testing.T) {
	tool := &config.Tool{Name: "tool", RequiresWhen: map[string]*config.Condition{"dep": {IsAndroid: new(false)}}}
	s := &config.Schema{Tools: map[string]*config.Tool{"tool": tool}}
	facts := map[string]*platform.Facts{
		"unknown": {},
		"false":   {IsAndroid: new(false)},
		"true":    {IsAndroid: new(true)},
	}
	for _, locked := range []string{"", "unknown", "false", "true"} {
		for current, f := range facts {
			l := &Lock{Version: CurrentVersion}
			if locked != "" {
				l.AndroidFacts = map[string]string{"tool": locked}
			}
			err := l.ValidateAndroid(s, f)
			if locked == current && err != nil {
				t.Fatalf("locked %q current %q: %v", locked, current, err)
			}
			if locked != current && err == nil {
				t.Fatalf("locked %q current %q accepted", locked, current)
			}
		}
	}
}
