package exec

import (
	"errors"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func TestLuaNativeMapHasNoImplicitFallback(t *testing.T) {
	s, err := config.ParseManifestBytes("go.lua", []byte(`return {name="golang",strategies={
 {method="native",pkg_overrides={apt="golang-go",pkg="golang-pkg"}},
 }}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := s.Tools["golang"]
	adapter := &lockCandidateAdapter{executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "native"}}}
	ex := newLockCandidateExecutor(&run.FakeRunner{}, adapter)
	if ex.hasApplicableNativeMethod(ex.newRunContext(t.Context(), s, "arch")) {
		t.Fatal("excluded map triggered index sync")
	}
	if applies, err := ex.LockToolApplies(tool, "arch"); err != nil || applies {
		t.Fatalf("arch coverage: %v %v", applies, err)
	}
	if _, err := ex.ResolveLockCandidate(t.Context(), tool, "arch"); !errors.Is(err, ErrToolNotApplicable) || adapter.resolveCall != 0 {
		t.Fatalf("arch resolution: %v", err)
	}
	for clan, want := range map[string]string{"debian": "golang-go", "freebsd": "golang-pkg", "termux": "golang-pkg"} {
		resolved, err := ex.ResolveLockCandidate(t.Context(), tool, clan)
		if err != nil || resolved.Plan.Identity.Package != want {
			t.Fatalf("%s: %q %v", clan, resolved.Plan.Identity.Package, err)
		}
	}
}

func TestLuaAmbiguityIsTerminalBeforeFallback(t *testing.T) {
	s, err := config.ParseManifestBytes("demo.lua", []byte(`return {name="demo",strategies={
 {method="github",repo="a/b",asset="demo.zip",distributions={
 {when={os={"linux"}}},{when={arch={"x86_64"}}}}},
 {method="cargo"},
 }}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := s.Tools["demo"]
	adapter := &lockCandidateAdapter{executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "cargo"}}}
	ex := newLockCandidateExecutor(&run.FakeRunner{}, adapter)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64"})(ex)
	var ambiguous *config.AmbiguousDistributionsError
	if _, err := ex.LockToolApplies(tool, "debian"); !errors.As(err, &ambiguous) {
		t.Fatalf("coverage: %v", err)
	}
	if _, err := ex.ResolveLockCandidate(t.Context(), tool, "debian"); !errors.As(err, &ambiguous) || adapter.resolveCall != 0 {
		t.Fatalf("resolution: %v", err)
	}
}
