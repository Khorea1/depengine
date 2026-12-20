package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	deplog "github.com/Khorea1/depengine/internal/log"
)

func TestProfileRejectsUnprovedRetention(t *testing.T) {
	http := `http = {url="https://example.org/demo", checksum="sha256:` + strings.Repeat("a", 64) + `"}`
	miss := `{when={os=["foreign-os"]}}`
	hit := `{when={os=["` + runtime.GOOS + `"]}}`
	fallback := "candidate_order=[{kind=\"github\"},{kind=\"http\"}]\n" +
		`github={repo="owner/project",asset="demo.zip",distributions=[` + miss + "]}\n" + http
	foreign := strings.Replace(http, "{", "{when={os=[\"foreign-os\"]},", 1)
	for _, tc := range []struct{ name, before, after, reason string }{
		{"excluded", http, foreign, "when_not_matched"},
		{"exclusion and identity drift", http, strings.ReplaceAll(foreign, "demo", "new"), "when_not_matched"},
		{"empty order", http, "candidate_order=[]\n" + http, "candidate_order"},
		{"fallback now ambiguous", fallback, strings.Replace(fallback, miss, hit+","+hit, 1), "specialization_failed"},
		{"URL", http, strings.ReplaceAll(http, "demo", "new"), "retention_intent_changed"},
		{"checksum", http, strings.ReplaceAll(http, strings.Repeat("a", 64), strings.Repeat("b", 64)), "retention_intent_changed"},
		{"policy", http, "candidate_order=[{kind=\"http\"}]\n" + http, "retention_intent_changed"},
		{"changed lock identity", http, http, "retention_intent_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			dir := t.TempDir()
			write := func(tool string) string {
				t.Helper()
				return writeUpdateTestSchema(t, dir, "schema_version=1\n[tools.dev]\ntags=[\"dev\"]\n"+http+"\n[tools.demo]\n"+tool)
			}
			path := write(tc.before)
			runTestUpdate(t, path, "")
			lockPath := lock.DefaultPath(path)
			if tc.name == "changed lock identity" {
				lk, err := lock.Load(lockPath)
				if err != nil {
					t.Fatal(err)
				}
				lk.UniversalProjection = strings.ReplaceAll(lk.UniversalProjection, "example.org/demo", "example.org/new")
				if err := lock.Save(lockPath, lk); err != nil {
					t.Fatal(err)
				}
			}
			read := func() []byte {
				t.Helper()
				buf, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
				if err != nil {
					t.Fatal(err)
				}
				return buf
			}
			before := read()
			write(tc.after)
			var log bytes.Buffer
			old := deplog.Default
			deplog.Default = deplog.New(&log, deplog.LevelInfo)
			t.Cleanup(func() { deplog.Default = old })
			if err := runTestUpdateResult(t, path, "dev"); err == nil || !strings.Contains(log.String(), "cannot retain pin") || !strings.Contains(log.String(), tc.reason) {
				t.Errorf("want named refusal %s, got %v and %s", tc.reason, err, &log)
			}
			if !bytes.Equal(before, read()) {
				t.Error("refused refresh changed lock")
			}
		})
	}
}

func TestUpdateRejectsExcludedRequiredTool(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := writeUpdateTestSchema(t, t.TempDir(), `schema_version=1
[tools.group]
requires=["dependency"]
[tools.dependency]
dependency_only=true
http={url="https://example.org/demo",when={os=["foreign-os"]},checksum="sha256:`+strings.Repeat("a", 64)+`"}
`)
	if err := runTestUpdateResult(t, path, ""); err == nil {
		t.Fatal("update generated a projection that cannot satisfy the required group")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "depengine.lock")); !os.IsNotExist(err) {
		t.Fatalf("update left a lock: %v", err)
	}
}
