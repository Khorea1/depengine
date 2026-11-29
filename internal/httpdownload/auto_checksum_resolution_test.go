package httpdownload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

// Lock projection must receive the concrete digest instead of a deferred one: a
// plan that still carries sha256:auto has no immutable identity, so the lock
// rejects it and every install re-verifies as TOFU.
func TestMaterializeIntegrityResolvesAutoChecksum(t *testing.T) {
	payload := []byte("payload\n")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metadata":
			_, _ = w.Write([]byte(`{"items":[{"filename":"asset","sha256":"` + hex.EncodeToString(sum[:]) + `"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{
		"url":                  server.URL + "/asset",
		"checksum":             "sha256:auto",
		"checksum_url":         server.URL + "/metadata",
		"checksum_file_format": "json",
	}}
	resolved := plan.New("demo", "http", true)
	resolved.Artifacts = []plan.Artifact{{URL: server.URL + "/asset", Checksum: "sha256:auto"}}

	if err := NewHTTPAdapter().MaterializeIntegrity(context.Background(), run.OSExecRunner{}, mc, &resolved); err != nil {
		t.Fatal(err)
	}
	want := "sha256:" + hex.EncodeToString(sum[:])
	if got := resolved.Artifacts[0].Checksum; got != want {
		t.Fatalf("artifact checksum = %q, want %q", got, want)
	}
	if mc.ResolvedChecksum != want {
		t.Fatalf("ResolvedChecksum = %q, want %q", mc.ResolvedChecksum, want)
	}
}

// A plan that already carries a concrete checksum, including one supplied by a
// frozen lock, must not be re-resolved over the network.
func TestMaterializeIntegrityKeepsConcreteChecksum(t *testing.T) {
	concrete := "sha256:" + strings.Repeat("a", 64)
	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{
		"url":      "https://example.invalid/asset",
		"checksum": concrete,
	}}
	resolved := plan.New("demo", "http", true)
	resolved.Artifacts = []plan.Artifact{{URL: "https://example.invalid/asset", Checksum: concrete}}

	if err := NewHTTPAdapter().MaterializeIntegrity(context.Background(), &run.FakeRunner{}, mc, &resolved); err != nil {
		t.Fatal(err)
	}
	if got := resolved.Artifacts[0].Checksum; got != concrete {
		t.Fatalf("artifact checksum = %q, want the declared %q", got, concrete)
	}
}
