package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
)

func TestPolicyInstallLockMissingOrInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "depengine.lock")
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": {Name: "demo", Recipe: &config.RecipeOrigin{Digest: "sha256:" + strings.Repeat("a", 64)}}}}
	p := installPlan{lockPath: path}
	if got, err := resolveInstallLock(p, schema, log.Default); err != nil || got != nil {
		t.Fatalf("missing lock = %+v, %v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock created: %v", err)
	}
	for _, contents := range []string{"invalid TOML [", "version = 999\n"} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := resolveInstallLock(p, schema, log.Default); err == nil || got != nil {
			t.Fatalf("invalid lock accepted: %+v, %v", got, err)
		}
		// #nosec G304 -- lock path created by the test itself.
		after, err := os.ReadFile(path)
		if err != nil || string(after) != contents {
			t.Fatalf("invalid lock changed: %q, %v", after, err)
		}
	}
}

func TestPolicyInstallLegacyLockReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "depengine.lock")
	first := &config.MethodCandidate{Kind: "git", Config: map[string]any{"url": "https://example.test/a.git", "branch": "main"}}
	second := &config.MethodCandidate{Kind: "git", Config: map[string]any{"url": "https://example.test/b.git", "branch": "main"}}
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{first, second}}
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}
	const revision = "0123456789abcdef0123456789abcdef01234567"
	old := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{"demo/git/1": {Selector: "branch:main", Revision: revision}, "outside/http/0": {Latest: "v9"}}, MethodsHash: map[string]string{"outside": "old"}, SourceHash: map[string]string{"outside/http/0": "old-source"}}
	if err := lock.Save(path, old); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- lock path created by the test itself.
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lk, err := resolveInstallLock(installPlan{lockPath: path}, schema, log.Default)
	if err != nil {
		t.Fatal(err)
	}
	apply := newLegacyCandidateApplier(lk)
	for _, tc := range []struct {
		method *config.MethodCandidate
		want   string
	}{{first, ""}, {second, revision}} {
		effective := *tc.method
		effective.LockedRevision = ""
		got, err := apply(context.Background(), tool, tc.method, &effective)
		if err != nil || got.LockedRevision != tc.want {
			t.Fatalf("effective candidate = %+v, %v", got, err)
		}
		if effective.LockedRevision != "" {
			t.Fatal("effective candidate mutated")
		}
	}
	// #nosec G304 -- lock path created by the test itself.
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("legacy lock changed: %v", err)
	}
}
