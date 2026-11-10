package oci

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

const manifest = `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","size":1},"layers":[]}`

func digest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func localTag(t *testing.T, serverURL string) name.Tag {
	t.Helper()
	tag, err := name.NewTag(strings.TrimPrefix(serverURL, "http://")+"/team/tool:stable", name.Insecure)
	if err != nil {
		t.Fatal(err)
	}
	return tag
}

func TestHeadGetDigestOnLoopback(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+":"+r.URL.Path)
		if r.URL.Path == "/v2/" {
			w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path != "/v2/team/tool/manifests/stable" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Docker-Content-Digest", digest(manifest))
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Content-Length", fmt.Sprint(len(manifest)))
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, manifest)
		}
	}))
	defer server.Close()

	ref := localTag(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	head, err := remote.Head(ref, remote.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	got, err := remote.Get(ref, remote.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	want := digest(manifest)
	if head.Digest.String() != want || got.Digest.String() != want {
		t.Fatalf("HEAD digest=%s GET digest=%s want=%s", head.Digest, got.Digest, want)
	}
	if strings.Join(methods, ",") != "GET:/v2/,HEAD:/v2/team/tool/manifests/stable,GET:/v2/,GET:/v2/team/tool/manifests/stable" {
		t.Fatalf("request methods = %v; this also records the extra v2 ping before each operation", methods)
	}
}

func TestBearerTokenEndpointOnLoopback(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" || r.URL.Path == "/v2/team/tool/manifests/stable" {
			if r.Header.Get("Authorization") != "Bearer local-token" {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="test",scope="repository:team/tool:pull"`, server.URL))
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
			w.Header().Set("Docker-Content-Digest", digest(manifest))
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			w.Header().Set("Content-Length", fmt.Sprint(len(manifest)))
			return
		}
		if r.URL.Path == "/token" {
			user, pass, ok := r.BasicAuth()
			if !ok || user != "fixture" || pass != "secret" {
				t.Errorf("token BasicAuth=(%q,%q,%v)", user, pass, ok)
			}
			_, _ = io.WriteString(w, `{"token":"local-token"}`)
			return
		}
		t.Errorf("unexpected path %s", r.URL.Path)
	}))
	defer server.Close()
	ref := localTag(t, server.URL)
	_, err := remote.Head(ref, remote.WithAuth(&authn.Basic{Username: "fixture", Password: "secret"}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestContextCancellationIsPassedToRequest(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := remote.Head(localTag(t, server.URL), remote.WithContext(ctx))
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled request returned no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request did not observe context cancellation")
	}
}
func TestManifestAboveProductionLimitIsAccepted(t *testing.T) {
	const size = (16 << 20) + 1
	body := strings.Repeat("x", size)
	sum := digest(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Docker-Content-Digest", sum)
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	got, err := remote.Get(localTag(t, server.URL))
	if err != nil {
		t.Fatal(err)
	}
	if got.Size != int64(size) {
		t.Fatalf("manifest size = %d, want %d", got.Size, size)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestDefaultPrivateRegistryUsesHTTP(t *testing.T) {
	tag, err := name.NewTag("10.23.45.67:5000/team/tool:stable")
	if err != nil {
		t.Fatal(err)
	}
	var observed []string
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme == "https" {
			return nil, fmt.Errorf("fixture: TLS unavailable")
		}
		observed = append(observed, req.URL.Scheme+"://"+req.URL.Host)
		header := http.Header{"Docker-Distribution-Api-Version": []string{"registry/2.0"}, "Content-Type": []string{"application/vnd.oci.image.manifest.v1+json"}, "Docker-Content-Digest": []string{digest(manifest)}}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})
	_, err = remote.Head(tag, remote.WithTransport(transport))
	if err != nil {
		t.Fatal(err)
	}
	seenHTTP := false
	for _, url := range observed {
		seenHTTP = seenHTTP || url == "http://10.23.45.67:5000"
	}
	if !seenHTTP {
		t.Fatalf("no HTTP request reached private registry: %q", observed)
	}
}

func TestSameHostHTTPSDowngradeIsFollowed(t *testing.T) {
	tag, err := name.NewTag("registry.example/team/tool:stable")
	if err != nil {
		t.Fatal(err)
	}
	var schemes []string
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		schemes = append(schemes, req.URL.Scheme)
		header := make(http.Header)
		status := http.StatusOK
		if len(schemes) == 1 {
			status = http.StatusFound
			header.Set("Location", "http://registry.example/v2/")
		} else {
			header.Set("Docker-Distribution-Api-Version", "registry/2.0")
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})
	_, _ = remote.Head(tag, remote.WithTransport(transport))
	if len(schemes) < 2 || schemes[0] != "https" || schemes[1] != "http" {
		t.Fatalf("observed redirect schemes: %v", schemes)
	}
}

func TestCrossHostRedirectAuthBehavior(t *testing.T) {
	tag, err := name.NewTag("registry.example/team/tool:stable")
	if err != nil {
		t.Fatal(err)
	}
	var authByHost = map[string][]string{}
	var redirected bool
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		authByHost[req.URL.Host] = append(authByHost[req.URL.Host], req.Header.Get("Authorization"))
		header := make(http.Header)
		status := http.StatusOK
		if req.URL.Host == "registry.example" && strings.Contains(req.URL.Path, "/manifests/") && !redirected {
			redirected = true
			status = http.StatusFound
			header.Set("Location", "https://other.example"+req.URL.Path)
		} else {
			header.Set("Docker-Distribution-Api-Version", "registry/2.0")
			header.Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			header.Set("Docker-Content-Digest", digest(manifest))
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})
	_, _ = remote.Head(tag, remote.WithAuth(&authn.Basic{Username: "user", Password: "secret"}), remote.WithTransport(transport))
	if !redirected || len(authByHost["other.example"]) == 0 {
		t.Fatalf("cross-host redirect not observed: %#v", authByHost)
	}
	for _, header := range authByHost["other.example"] {
		if header != "" {
			t.Fatalf("Authorization leaked to other host: %#v", authByHost)
		}
	}
}
