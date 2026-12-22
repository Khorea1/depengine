package plan_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/plan"
)

// VerifyLockIntent is the repin proof: unresolved declaration intent must
// not contradict the pin, while fields only resolution can fill stay empty
// in the intent and cannot contradict anything.
func TestVerifyLockIntent(t *testing.T) {
	checksum := "sha256:" + strings.Repeat("a", 64)
	pinned := plan.LockProjection{
		Version:   plan.CurrentLockVersion,
		Tool:      plan.ToolIdentity{Name: "tool"},
		Candidate: plan.CandidateIdentity{Method: "http", Explicit: true},
		Stability: plan.LockImmutable,
		Identity: plan.LockIdentity{
			Version: "1.2.3",
			Artifacts: []plan.LockedArtifact{{
				Kind:     plan.ArtifactArchive,
				URL:      "https://example.com/tool/1.2.3/tool.tar.gz",
				Checksum: checksum,
			}},
		},
	}
	intent := func() plan.ResolvedInstallPlan {
		p := plan.New("tool", "http", true)
		p.Artifacts = []plan.Artifact{{
			Kind:     plan.ArtifactArchive,
			URL:      "https://example.com/tool/{latest}/tool.tar.gz",
			Checksum: "sha256:auto",
		}}
		return p
	}
	if err := plan.VerifyLockIntent(pinned, intent()); err != nil {
		t.Fatalf("template intent against concrete pin: %v", err)
	}

	for _, tc := range []struct {
		name string
		edit func(*plan.ResolvedInstallPlan)
	}{
		{"candidate changed", func(p *plan.ResolvedInstallPlan) { p.Candidate.Method = "git" }},
		{"url host changed", func(p *plan.ResolvedInstallPlan) {
			p.Artifacts[0].URL = "https://other.example.com/tool/{latest}/tool.tar.gz"
		}},
		{"url template emptied", func(p *plan.ResolvedInstallPlan) {
			p.Artifacts[0].URL = "https://example.com/tool//tool.tar.gz"
		}},
		{"literal checksum changed", func(p *plan.ResolvedInstallPlan) {
			p.Artifacts[0].Checksum = "sha256:" + strings.Repeat("b", 64)
		}},
		{"artifact dropped", func(p *plan.ResolvedInstallPlan) { p.Artifacts = nil }},
		{"exact version contradicts pin", func(p *plan.ResolvedInstallPlan) {
			p.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionExact, Value: "2.0.0"}
			p.Identity.Version = "2.0.0"
		}},
		{"package contradicts pin", func(p *plan.ResolvedInstallPlan) { p.Identity.Package = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := intent()
			if tc.name == "package contradicts pin" {
				pinnedWithPackage := pinned
				pinnedWithPackage.Identity.Package = "tool-pkg"
				tc.edit(&changed)
				if err := plan.VerifyLockIntent(pinnedWithPackage, changed); !errors.Is(err, plan.ErrLockMismatch) {
					t.Fatalf("VerifyLockIntent() error = %v, want ErrLockMismatch", err)
				}
				return
			}
			tc.edit(&changed)
			if err := plan.VerifyLockIntent(pinned, changed); !errors.Is(err, plan.ErrLockMismatch) {
				t.Fatalf("VerifyLockIntent() error = %v, want ErrLockMismatch", err)
			}
		})
	}
}
