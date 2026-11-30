package lock

import (
	"reflect"
	"testing"

	"github.com/Khorea1/depengine/internal/plan"
)

func TestNewUniversalSetsVersionAndRoundTripsProjection(t *testing.T) {
	document, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{universalTestPlan()})
	if err != nil {
		t.Fatalf("BuildLockDocument() error: %v", err)
	}

	got, err := NewUniversal(document, nil, nil)
	if err != nil {
		t.Fatalf("NewUniversal() error: %v", err)
	}
	if got.Version != CurrentVersion {
		t.Fatalf("Version = %d, want %d", got.Version, CurrentVersion)
	}
	decoded, err := got.ProjectionDocument()
	if err != nil {
		t.Fatalf("ProjectionDocument() error: %v", err)
	}
	if !reflect.DeepEqual(decoded, document) {
		t.Fatalf("projection round trip differs\n got: %#v\nwant: %#v", decoded, document)
	}
}

func TestNewUniversalCopiesMetadataWithoutLegacyPins(t *testing.T) {
	document, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{universalTestPlan()})
	if err != nil {
		t.Fatalf("BuildLockDocument() error: %v", err)
	}
	methods := map[string]string{"tool": "method-hash"}
	sources := map[string]string{"tool/git/0": "source-hash"}

	got, err := NewUniversal(document, methods, sources)
	if err != nil {
		t.Fatalf("NewUniversal() error: %v", err)
	}
	methods["tool"] = "changed"
	sources["tool/git/0"] = "changed"

	if got.MethodsHash["tool"] != "method-hash" {
		t.Errorf("MethodsHash[tool] = %q, want method-hash", got.MethodsHash["tool"])
	}
	if got.SourceHash["tool/git/0"] != "source-hash" {
		t.Errorf("SourceHash[tool/git/0] = %q, want source-hash", got.SourceHash["tool/git/0"])
	}
	if len(got.Tools) != 0 {
		t.Errorf("constructor emitted legacy pins: %+v", got.Tools)
	}
}

func TestNewUniversalRejectsInvalidProjection(t *testing.T) {
	if _, err := NewUniversal(plan.LockDocument{}, nil, nil); err == nil {
		t.Fatal("NewUniversal() accepted an invalid projection")
	}
}
func universalTestPlan() plan.ResolvedInstallPlan {
	p := plan.New("tool", "native", true)
	p.Identity.Package = "tool"
	p.Identity.Version = "1.0.0"
	return p
}
