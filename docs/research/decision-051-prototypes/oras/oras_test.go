package orasprobe

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/containerregistry"
	"oras.land/oras-go/v2/registry/remote"
)

func TestDifferential(t *testing.T) {
	body := `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}`
	good := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body)))
	for _, tc := range []struct {
		name    string
		head    int
		digest  string
		payload string
	}{
		{"normal", 200, good, body}, {"missing-head-digest", 200, "", body}, {"head-not-allowed", 405, "", body}, {"invalid-digest", 200, "sha256:invalid", body},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					if tc.digest != "" {
						w.Header().Set("Docker-Content-Digest", tc.digest)
					}
					w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
					w.Header().Set("Content-Length", fmt.Sprint(len(tc.payload)))
					w.WriteHeader(tc.head)
					return
				}
				w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
				_, _ = w.Write([]byte(tc.payload))
			}))
			defer s.Close()
			host := strings.TrimPrefix(s.URL, "http://")
			source := host + "/team/tool"
			got, err := containerregistry.ResolveTagDigest(context.Background(), source, "stable", nil)
			repo, e := remote.NewRepository(source)
			if e != nil {
				t.Fatal(e)
			}
			repo.PlainHTTP = true
			desc, oe := repo.Resolve(context.Background(), "stable")
			t.Logf("production digest=%s err=%v; ORAS digest=%s err=%v", got, err, desc.Digest, oe)
		})
	}
}

func TestInsecureRedirect(t *testing.T) {
	var received bool
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = true
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Content-Length", "2")
		w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
	}))
	defer dst.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dst.URL, http.StatusFound) }))
	defer tls.Close()
	source := strings.TrimPrefix(tls.URL, "https://") + "/team/tool"
	repo, err := remote.NewRepository(source)
	if err != nil {
		t.Fatal(err)
	}
	repo.Client = tls.Client()
	_, err = repo.Resolve(context.Background(), "stable")
	t.Logf("ORAS HTTPS-to-HTTP followed=%t error=%v", received, err)
}
