package planner_test

import (
	"testing"

	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
)

func TestBuildCandidateIntentVersionSemantics(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		config map[string]any
		mode   plan.VersionMode
	}{
		{name: "git branch", kind: "git", config: map[string]any{"url": "https://example.test/tool.git", "branch": "main"}, mode: plan.VersionGitBranch},
		{name: "container tag", kind: "container", config: map[string]any{"manager": "podman", "source": "example/tool", "tag": "edge"}, mode: plan.VersionContainerTag},
		{name: "snap branch", kind: "snap", config: map[string]any{"pkg": "demo", "branch": "edge-fix"}, mode: plan.VersionChannel},
		{name: "github branch selector", kind: "github", config: map[string]any{"repo": "org/tool", "asset": "tool.tar.gz", "branch": "edge"}},
		{name: "HTTP Go latest", kind: "http", config: map[string]any{"url": "https://go.dev/dl/go{version}.linux-amd64.tar.gz", "version_source": "go-json", "version": "latest", "checksum": "sha256:auto", "checksum_url": "https://go.dev/dl/?mode=json&include=all", "checksum_file_format": "json"}, mode: plan.VersionLatest},
		{name: "HTTP Go stable line", kind: "http", config: map[string]any{"url": "https://go.dev/dl/go{version}.linux-amd64.tar.gz", "version_source": "go-json", "version": "1.27", "checksum": "sha256:auto", "checksum_url": "https://go.dev/dl/?mode=json&include=all", "checksum_file_format": "json"}, mode: plan.VersionConstraint},
		{name: "HTTP Go exact", kind: "http", config: map[string]any{"url": "https://go.dev/dl/go{version}.linux-amd64.tar.gz", "version_source": "go-json", "version": "1.27.0", "checksum": "sha256:auto", "checksum_url": "https://go.dev/dl/?mode=json&include=all", "checksum_file_format": "json"}, mode: plan.VersionExact},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertVersionMode(t, tt.kind, tt.config, tt.mode)
		})
	}
}

func assertVersionMode(t *testing.T, kind string, cfg map[string]any, mode plan.VersionMode) {
	t.Helper()
	tool, method := candidate("demo", kind, cfg)
	p, err := planner.BuildCandidateIntent(tool, method)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error: %v", err)
	}
	if mode == "" && p.Identity.RequestedVersion != nil {
		t.Fatalf("requested version = %+v, want nil", p.Identity.RequestedVersion)
	}
	if mode != "" && (p.Identity.RequestedVersion == nil || p.Identity.RequestedVersion.Mode != mode) {
		t.Fatalf("requested version = %+v, want mode %q", p.Identity.RequestedVersion, mode)
	}
}

// A requested Go exact version is not yet a verified concrete identity.
// Go's first minor release is tagged go1.27, not go1.27.0; the resolver
// must bind the actual publisher version before a lock can be created.
func TestGoExactRequestedVersionRequiresMetadata(t *testing.T) {
	tool, method := candidate("golang", "http", map[string]any{
		"url": "https://go.dev/dl/go{version}.linux-amd64.tar.gz", "version_source": "go-json", "version": "1.27.0",
		"checksum": "sha256:auto", "checksum_url": "https://go.dev/dl/?mode=json&include=all", "checksum_file_format": "json",
	})
	intent, err := planner.BuildCandidateIntent(tool, method)
	if err != nil {
		t.Fatal(err)
	}
	if intent.Identity.Version != "" || intent.Identity.RequestedVersion == nil || intent.Identity.RequestedVersion.Value != "1.27.0" {
		t.Fatalf("unexpected exact Go version intent: %+v", intent.Identity)
	}
}
