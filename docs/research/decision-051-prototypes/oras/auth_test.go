package orasprobe

import (
	"context"
	"fmt"
	"github.com/Khorea1/depengine/internal/containerregistry"
	"net/http"
	"net/http/httptest"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"strings"
	"testing"
)

func TestBearerManifestChallenge(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/team/tool/manifests/stable":
			if r.Header.Get("Authorization") == "Bearer test-token" {
				w.Header().Set("Docker-Content-Digest", digest)
				w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
				w.Header().Set("Content-Length", "2")
				return
			}
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="test",scope="repository:team/tool:pull"`, s.URL))
			w.WriteHeader(401)
		case "/token":
			u, p, ok := r.BasicAuth()
			if !ok || u != "user" || p != "secret" {
				w.WriteHeader(403)
				return
			}
			_, _ = w.Write([]byte(`{"token":"test-token"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	source := strings.TrimPrefix(s.URL, "http://") + "/team/tool"
	d, e := containerregistry.ResolveTagDigest(context.Background(), source, "stable", &containerregistry.Credentials{Username: "user", Secret: "secret"})
	repo, _ := remote.NewRepository(source)
	repo.PlainHTTP = true
	repo.Client = &auth.Client{Credential: auth.StaticCredential(strings.Split(source, "/")[0], auth.Credential{Username: "user", Password: "secret"})}
	od, oe := repo.Resolve(context.Background(), "stable")
	t.Logf("production digest=%s err=%v ORAS digest=%s err=%v", d, e, od.Digest, oe)
}
