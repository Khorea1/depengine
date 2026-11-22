package httpdownload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func TestGoVersionMetadataResolvePlan(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	payload := []byte("not a go distribution archive\n")
	digest := sha256.Sum256(payload)
	sha := hex.EncodeToString(digest[:])
	release := func(version string, stable bool, hash string) goReleaseIndexEntry {
		r := goReleaseIndexEntry{Version: "go" + version, Stable: stable}
		r.Files = append(r.Files, struct {
			Filename string `json:"filename"`
			SHA256   string `json:"sha256"`
		}{Filename: "go" + version + ".linux-amd64.tar.gz", SHA256: hash})
		return r
	}
	index := []goReleaseIndexEntry{release("1.27.3", true, strings.Repeat("3", 64)), release("1.26.9", true, strings.Repeat("2", 64)), release("1.28rc1", false, strings.Repeat("8", 64)), release("1.27.4", true, sha), release("1.27", true, strings.Repeat("1", 64))}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index":
			requests++
			_ = json.NewEncoder(w).Encode(index)
		case "/dl/go1.27.4.linux-amd64.tar.gz":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, tt := range []struct{ name, version, want, checksum string }{
		{"latest", "latest", "1.27.4", sha},
		{"minor", "1.27", "1.27.4", sha},
		{"exact", "1.27.3", "1.27.3", strings.Repeat("3", 64)},
		{"old minor", "1.26", "1.26.9", strings.Repeat("2", 64)},
		{"first exact release normalized", "1.27.0", "1.27", strings.Repeat("1", 64)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{
				"url":            server.URL + "/dl/go{version}.linux-amd64.tar.gz",
				"version_source": "go-json", "version": tt.version,
				"checksum": "sha256:auto", "checksum_url": server.URL + "/index", "checksum_file_format": "json",
			}}
			candidate := plan.New("golang", "http", true)
			result, err := NewHTTPAdapter().ResolvePlan(context.Background(), run.OSExecRunner{}, &config.Tool{Name: "golang"}, mc, &candidate)
			if err != nil {
				t.Fatal(err)
			}
			if result.Identity.Version != tt.want || result.Artifacts[0].URL != server.URL+"/dl/go"+tt.want+".linux-amd64.tar.gz" || result.Artifacts[0].Checksum != "sha256:"+tt.checksum {
				t.Fatalf("resolved %#v", result)
			}
			projection, err := plan.ProjectLock(*result)
			if err != nil {
				t.Fatal(err)
			}
			if err := projection.RequireImmutable(); err != nil {
				t.Fatal(err)
			}
		})
	}
	if requests != 5 {
		t.Fatalf("index requests=%d; want 5", requests)
	}
	// A frozen install must use the resolved checksum, not query the moving index.
	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{"version_source": "go-json", "version": "latest", "url": server.URL + "/dl/go{version}.linux-amd64.tar.gz", "checksum": "sha256:auto", "checksum_url": server.URL + "/index", "checksum_file_format": "json", "extract_to": t.TempDir(), "sudo_required": false}}
	candidate := plan.New("golang", "http", true)
	resolved, err := NewHTTPAdapter().ResolvePlan(context.Background(), run.OSExecRunner{}, &config.Tool{Name: "golang"}, mc, &candidate)
	if err != nil {
		t.Fatal(err)
	}
	before := requests
	// Cannot extract fake .tar.gz, but integrity is verified before extraction.
	index[3].Files[0].SHA256 = strings.Repeat("b", 64)
	err = NewHTTPAdapter().InstallResolved(context.Background(), run.OSExecRunner{}, &config.Tool{Name: "golang"}, mc, resolved)
	if requests != before {
		t.Fatalf("install re-queried index (%d -> %d)", before, requests)
	}
	if err == nil {
		t.Fatal("expected fake archive extraction to fail after pinned integrity check")
	}
	// Replacing the payload produces a terminal checksum mismatch.
	// The same locked resolved artifact identity must not silently change.
	file := filepath.Join(t.TempDir(), "bad")
	if err := os.WriteFile(file, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(VerifyChecksum(file, resolved.Artifacts[0].Checksum), ErrChecksumMismatch) {
		t.Fatal("changed bytes must fail checksum")
	}
}

func TestGoVersionMetadataFailures(t *testing.T) {
	release := goReleaseIndexEntry{Version: "go1.27.4", Stable: true}
	for _, tt := range []struct {
		name, request string
		index         []goReleaseIndexEntry
		want          string
	}{
		{"bad selector", "1.27.4-pre1", []goReleaseIndexEntry{release}, "invalid"},
		{"publisher prefix is not a selector", "go1.27.4", []goReleaseIndexEntry{release}, "invalid"},
		{"missing stable", "latest", []goReleaseIndexEntry{{Version: "go1.27.4", Stable: false}}, "unavailable"},
		{"unavailable exact", "1.26.3", []goReleaseIndexEntry{release}, "unavailable"},
		{"duplicate release", "latest", []goReleaseIndexEntry{release, release}, "ambiguous"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := selectGoRelease(tt.index, tt.request)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err=%v want %q", err, tt.want)
			}
		})
	}
}
