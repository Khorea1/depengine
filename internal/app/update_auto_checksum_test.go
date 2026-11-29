package app

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
)

// A schema whose only checksum is deferred must still produce a v2 projection
// on its first update: resolution fetches the published sidecar instead of
// leaving the lock unpinnable forever.
func TestRunUpdateMaterializesAutoChecksumWithoutPreviousProjection(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	payload := []byte("payload\n")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/asset":
			_, _ = w.Write(payload)
		case "/metadata":
			_, _ = w.Write([]byte(`{"items":[{"filename":"asset","sha256":"` + hex.EncodeToString(sum[:]) + `"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.demo.http]\n"+
		"url = \""+server.URL+"/asset\"\n"+
		"checksum = \"sha256:auto\"\n"+
		"checksum_url = \""+server.URL+"/metadata\"\n"+
		"checksum_file_format = \"json\"\n")

	runTestUpdate(t, schemaPath, "")

	got, err := lock.Load(lock.DefaultPath(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Version != lock.CurrentVersion {
		t.Fatalf("lock = %+v, want a v%d projection", got, lock.CurrentVersion)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := document.EntryForTool("demo")
	if !ok || len(entry.Identity.Artifacts) != 1 {
		t.Fatalf("projection entry = %#v, want one artifact", entry)
	}
	if want := "sha256:" + hex.EncodeToString(sum[:]); entry.Identity.Artifacts[0].Checksum != want {
		t.Fatalf("projected checksum = %q, want the published %q", entry.Identity.Artifacts[0].Checksum, want)
	}
}
