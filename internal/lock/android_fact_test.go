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
