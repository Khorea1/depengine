package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	deplog "github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
)

func TestProfileStaticCoverage(t *testing.T) {
	artifact := `http = {url="https://example.org/file",checksum="sha256:` + strings.Repeat("a", 64) + `"}`
	const excluded = `github = {repo="owner/project",asset="demo.zip",distributions=[{when={os=["not-this-os"]}}]}`
	when := strings.Replace(artifact, "{", `{when={os=["not-this-os"]},`, 1)
	match := `{when={os=["` + runtime.GOOS + `"]}}`
	ambiguous := `github = {repo="owner/project",asset="demo.zip",distributions=[` + match + "," + match + `]}`
	const httpOnly = `candidate_order = [{kind="http"}]` + "\n"
	const githubOnly = `candidate_order = [{kind="github"}]` + "\n"
	const fallback = `candidate_order = [{kind="github"},{kind="http"}]` + "\n"
	for _, tc := range []struct {
		name, outside string
		initial       bool // include outside in the initial full update
		failure       string
	}{
		{"distribution", githubOnly + excluded, true, ""},
		{"when", httpOnly + when, true, ""},
		{"retained", "metadata", true, ""},
		{"no speculative fetch", "metadata", false, "is not present in lock"},
		{"missing", httpOnly + artifact, false, "is not present in lock"},
		{"fallback", fallback + excluded + "\n" + artifact, false, "is not present in lock"},
		{"empty", "candidate_order = []\n" + artifact, false, "no applicable method candidate"},
		{"ambiguous", githubOnly + ambiguous, false, "distributions match this host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			var requests atomic.Int32
			outside := tc.outside
			if outside == "metadata" {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					requests.Add(1)
					_, _ = w.Write([]byte(`{"items":[{"filename":"asset","sha256":"` + strings.Repeat("b", 64) + `"}]}`))
				}))
				defer server.Close()
				outside = httpOnly + `http = {url="` + server.URL + `/asset",checksum="sha256:auto",checksum_url="` + server.URL + `/metadata",checksum_file_format="json"}`
			}
			path := filepath.Join(t.TempDir(), "schema.toml")
			write := func(includeOutside bool) {
				t.Helper()
				src := `schema_version = 1
[tools.dev]
tags = ["dev"]
` + httpOnly + artifact
				if includeOutside {
					src += "\n[tools.outside]\n" + outside
				}
				if err := os.WriteFile(path, []byte(src), 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() ([]byte, plan.LockDocument) {
				t.Helper()
				file := lock.DefaultPath(path)
				data, err := os.ReadFile(file) // #nosec G304 -- fixed lock name under t.TempDir().
				if err != nil {
					t.Fatal(err)
				}
				lk, err := lock.Load(file)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := lk.ProjectionDocument()
				if err != nil {
					t.Fatal(err)
				}
				return data, doc
			}
			write(tc.initial)
			runTestUpdate(t, path, "")
			before, full := read()
			if _, present := full.EntryForTool("outside"); present != (tc.name == "retained") {
				t.Fatalf("unexpected initial coverage: %+v", full)
			}
			if !tc.initial {
				write(true)
			}
			if tc.name == "retained" && requests.Load() == 0 {
				t.Fatal("full update did not exercise metadata endpoint")
			}
			requests.Store(0)
			var buf bytes.Buffer
			old := deplog.Default
			t.Cleanup(func() { deplog.Default = old })
			deplog.Default = deplog.New(&buf, deplog.LevelError)
			err := runTestUpdateResult(t, path, "dev")
			log := buf.String()
			if requests.Load() != 0 {
				t.Fatal("profile fetched out-of-profile metadata")
			}
			after, partial := read()
			if tc.failure != "" {
				if err == nil || !strings.Contains(log, tc.failure) || !bytes.Equal(before, after) {
					t.Fatalf("expected %q without lock mutation, got %v: %s", tc.failure, err, log)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(full, partial) {
				t.Fatalf("profile changed full projection or failed: %v %s", err, log)
			}
			if err := runFrozenInstallDryRun(t, path, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}
