package exec

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

type integrityAdapter struct {
	executorAdapterV2Double
	materialized int
	materialErr  error
}

func (a *integrityAdapter) Available(context.Context, run.Runner) bool { return true }

func (a *integrityAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (a *integrityAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func (a *integrityAdapter) MaterializeIntegrity(_ context.Context, _ run.Runner, _ *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if a.materialErr != nil {
		return a.materialErr
	}
	a.materialized++
	resolved.Artifacts[0].Checksum = "sha256:" + strings.Repeat("b", 64)
	return nil
}

func deferredChecksumPlan() plan.ResolvedInstallPlan {
	resolved := plan.New("demo", "cargo", true)
	resolved.Artifacts = []plan.Artifact{{URL: "https://example.invalid/asset", Checksum: "sha256:auto"}}
	return resolved
}

// Lock projection needs a concrete identity, so lock generation asks the
// selected adapter to fill a deferred checksum.
func TestMaterializeIntegrityDelegatesToSupportingAdapter(t *testing.T) {
	adapter := &integrityAdapter{executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "cargo"}}}
	ex := newLockCandidateExecutor(&run.FakeRunner{}, adapter)

	resolved := deferredChecksumPlan()
	if err := ex.MaterializeIntegrity(context.Background(), lockCandidate("cargo", "cargo", "demo"), &resolved); err != nil {
		t.Fatal(err)
	}
	if adapter.materialized != 1 {
		t.Fatalf("MaterializeIntegrity calls = %d, want 1", adapter.materialized)
	}
	want := "sha256:" + strings.Repeat("b", 64)
	if got := resolved.Artifacts[0].Checksum; got != want {
		t.Fatalf("plan checksum = %q, want %q", got, want)
	}
}

// Adapters that always resolve concrete integrity leave the plan untouched.
func TestMaterializeIntegrityIgnoresAdapterWithoutSupport(t *testing.T) {
	adapter := &lockCandidateAdapter{executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "cargo"}}}
	ex := newLockCandidateExecutor(&run.FakeRunner{}, adapter)

	resolved := deferredChecksumPlan()
	if err := ex.MaterializeIntegrity(context.Background(), lockCandidate("cargo", "cargo", "demo"), &resolved); err != nil {
		t.Fatal(err)
	}
	if got := resolved.Artifacts[0].Checksum; got != "sha256:auto" {
		t.Fatalf("plan checksum = %q, want it untouched", got)
	}
}

func TestMaterializeIntegrityPropagatesFailure(t *testing.T) {
	adapter := &integrityAdapter{
		executorAdapterV2Double: executorAdapterV2Double{testMockAdapter: testMockAdapter{kindValue: "cargo"}},
		materialErr:             errors.New("sidecar unavailable"),
	}
	ex := newLockCandidateExecutor(&run.FakeRunner{}, adapter)

	resolved := deferredChecksumPlan()
	err := ex.MaterializeIntegrity(context.Background(), lockCandidate("cargo", "cargo", "demo"), &resolved)
	if err == nil || !strings.Contains(err.Error(), "sidecar unavailable") {
		t.Fatalf("MaterializeIntegrity() error = %v, want the materialization failure", err)
	}
}
