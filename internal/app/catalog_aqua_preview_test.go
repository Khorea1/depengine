package app

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

const aquaPreviewFixture = `packages:
  - type: github_release
    repo_owner: example
    repo_name: demo
    asset: demo-{{.Version}}-{{.Arch}}.tgz
    supported_envs: [linux]
    replacements:
      amd64: x86_64
    files:
      - name: demo
        src: release-{{.Version}}-{{.Arch}}/demo
      - name: helper
        src: release-{{.Version}}-{{.Arch}}/helper
    checksum:
      type: github_release
      asset: "{{.Asset}}.sha256.txt"
      file_format: raw
      algorithm: sha256
`

func TestAquaOfflinePreview(t *testing.T) {
	raw := []byte(aquaPreviewFixture)
	source := fmt.Sprintf("%x", sha256.Sum256(raw))
	revision, artifact := strings.Repeat("a", 40), strings.Repeat("b", 64)
	result, err := translateAquaOffline("demo", raw, source, revision, "v1.2.3", artifact)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"release-v1.2.3-x86_64/helper", "sha256:" + artifact, "linux/amd64 only", "revision asserted by operator (not verified)", "direct GitHub release URL", `method_only = ["http"] excludes native and other fallback`} {
		if !strings.Contains(string(result), want) {
			t.Errorf("preview missing %q: %s", want, result)
		}
	}
	if _, err := translateAquaOffline("demo", raw, strings.Repeat("0", 64), revision, "v1.2.3", artifact); err == nil {
		t.Error("accepted mismatched source digest")
	}
	if _, err := translateAquaOffline("demo", raw, source, "invalid", "v1.2.3", artifact); err == nil {
		t.Error("accepted malformed revision")
	}
	if _, err := translateAquaOffline("demo", raw, source, revision, "v1.2.3", "invalid"); err == nil {
		t.Error("accepted malformed artifact hash")
	}
	for _, changed := range []string{
		strings.Replace(aquaPreviewFixture, "[linux]", "[darwin]", 1),
		strings.Replace(aquaPreviewFixture, "[linux]", "[amd64]", 1),
		strings.Replace(aquaPreviewFixture, "repo_owner: example", "repo_owner: !!str example", 1),
		strings.Replace(aquaPreviewFixture, "repo_owner: example", "repo_owner: &x example", 1),
		strings.Replace(aquaPreviewFixture, "repo_owner: example", "repo_owner: true", 1),
		strings.Replace(aquaPreviewFixture, "src: release-{{.Version}}-{{.Arch}}/demo", "src: ../outside", 1),
		strings.Replace(aquaPreviewFixture, "{{.Version}}", "{{trimV .Version}}", 1),
		strings.Repeat(" ", aquaOfflineMaxBytes+1),
	} {
		input := []byte(changed)
		hash := fmt.Sprintf("%x", sha256.Sum256(input))
		if _, err := translateAquaOffline("demo", input, hash, revision, "v1.2.3", artifact); err == nil {
			t.Errorf("accepted unsupported Aqua input")
		}
	}
	for _, extra := range []string{"    version_overrides: []\n", "    github_artifact_attestations: {}\n", "    private: true\n"} {
		changed := []byte(aquaPreviewFixture + extra)
		hash := fmt.Sprintf("%x", sha256.Sum256(changed))
		if _, err := translateAquaOffline("demo", changed, hash, revision, "v1.2.3", artifact); err == nil {
			t.Errorf("accepted unsupported field: %s", extra)
		}
	}
}
