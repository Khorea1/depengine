package httpdownload

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/exectest"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func TestScopedArtifactVerificationUsesEffectivePlacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher fixture")
	}
	exectest.SetHome(t, t.TempDir())
	for _, kind := range []string{"http", "github"} {
		for _, scope := range []string{"user", "system"} {
			for _, archive := range []bool{false, true} {
				t.Run(kind+"/"+scope+"/archive="+map[bool]string{true: "yes", false: "no"}[archive], func(t *testing.T) {
					root := t.TempDir()
					payload := filepath.Join(root, "payload")
					links := filepath.Join(root, "links")
					if err := os.MkdirAll(payload, 0o750); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(links, 0o750); err != nil {
						t.Fatal(err)
					}
					tool := &config.Tool{Name: "demo"}
					method := &config.MethodCandidate{Kind: kind, Config: map[string]any{"scope": scope, "extract_to": payload, "link_dir": links, "url": "https://example.test/demo"}}
					file := "demo"
					if archive {
						method.Config["url"] = "https://example.test/demo.zip"
						method.Config["entrypoints"] = map[string]string{"demo": "bin/demo"}
						method.OwnsArchivePayload = true
						file = "bin/demo"
						if err := os.MkdirAll(filepath.Join(payload, "bin"), 0o750); err != nil {
							t.Fatal(err)
						}
						owner, err := expectedArchiveOwnership(tool, method)
						if err != nil {
							t.Fatal(err)
						}
						if err := writeArchiveOwnership(payload, owner); err != nil {
							t.Fatal(err)
						}
					}

					// #nosec G306 -- the fixture must be executable.
					if err := os.WriteFile(filepath.Join(payload, file), []byte("payload"), 0o700); err != nil {
						t.Fatal(err)
					}
					launcher := filepath.Join(links, "demo")
					if err := os.Symlink(filepath.Join(payload, file), launcher); err != nil {
						t.Fatal(err)
					}
					ex := exec.New()
					exec.WithRunner(run.OSExecRunner{})(ex)
					exec.WithAdapters(NewHTTPAdapter(), NewGitHubAdapter())(ex)
					resolved := plan.New("demo", kind, true)
					resolved.Identity.Package = "demo"
					resolved.Identity.Scope = scope
					for range 2 {
						v, err := ex.VerifyResolvedCandidate(context.Background(), tool, method, &resolved)
						if err != nil || v.State != plan.StateSatisfied {
							t.Fatalf("verification = %+v, %v", v, err)
						}
						for _, f := range v.KnownFields {
							if f == plan.FieldScope {
								t.Fatal("scope was fabricated")
							}
						}
					}
					if archive {
						if err := os.Remove(filepath.Join(payload, archiveOwnershipMarkerName)); err != nil {
							t.Fatal(err)
						}
						v, err := ex.VerifyResolvedCandidate(context.Background(), tool, method, &resolved)
						if err != nil || v.State != plan.StateBroken || !strings.Contains(v.Detail, "ownership") {
							t.Fatalf("missing ownership = %+v, %v", v, err)
						}
						owner, err := expectedArchiveOwnership(tool, method)
						if err != nil {
							t.Fatal(err)
						}
						if err := writeArchiveOwnership(payload, owner); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.Remove(launcher); err != nil {
						t.Fatal(err)
					}
					v, err := ex.VerifyResolvedCandidate(context.Background(), tool, method, &resolved)
					if err != nil || v.State != plan.StateBroken || !strings.Contains(v.Detail, "launcher") {
						t.Fatalf("missing launcher = %+v, %v", v, err)
					}
				})
			}
		}
	}
}
