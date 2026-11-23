package httpdownload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/run"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseChecksumJSON(t *testing.T) {
	good := strings.Repeat("a", 64)
	tests := []struct{ name, input, filename, want, errContains string }{
		{"go JSON", `[{"version":"go1.27.4","stable":true,"files":[{"filename":"go1.27.4.linux-amd64.tar.gz","sha256":"` + good + `"},{"filename":"go1.27.4.darwin-arm64.tar.gz","sha256":"` + strings.Repeat("b", 64) + `"}]}]`, "go1.27.4.linux-amd64.tar.gz", good, ""},
		{"missing", `[{}]`, "go1.27.4.linux-amd64.tar.gz", "", "no entry"},
		{"invalid digest", `{"filename":"f","sha256":"broken"}`, "f", "", "invalid"},
		{"wrong algorithm", `{"filename":"f","md5":"` + strings.Repeat("a", 32) + `"}`, "f", "", "lacks sha256"},
		{"duplicate", `[{"filename":"f","sha256":"` + good + `"},{"filename":"f","sha256":"` + good + `"}]`, "f", "", "ambiguous"},
		{"bad JSON", `[`, "f", "", "invalid"},
		{"trailing", `{} {}`, "f", "", "trailing"},
		{"wrong type", `"hello"`, "f", "", "root"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseChecksumJSON(strings.NewReader(tt.input), tt.filename, "sha256")
			if tt.errContains == "" {
				if err != nil || got != tt.want {
					t.Fatalf("got %q error %v", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.errContains) {
				t.Fatalf("error=%v, want %q", err, tt.errContains)
			}
		})
	}
}

func TestJSONChecksumFetchAndVerify(t *testing.T) {
	payload := []byte("verified JSON payload\n")
	sum := sha256.Sum256(payload)
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/asset":
			_, _ = w.Write(payload)
		case "/metadata":
			hits++
			_, _ = w.Write([]byte(`{"items":[{"filename":"asset","sha256":"` + hex.EncodeToString(sum[:]) + `"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{
		"url": server.URL + "/asset", "checksum": "sha256:auto", "checksum_url": server.URL + "/metadata", "checksum_file_format": "json",
		"extract_to": dir, "binary": "verified", "sudo_required": false,
	}}
	if err := NewHTTPAdapter().Install(context.Background(), run.OSExecRunner{}, &config.Tool{Name: "verified"}, mc); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("metadata hits=%d", hits)
	}
	data, err := os.ReadFile(filepath.Join(dir, "verified")) //nolint:gosec // G304: dir is this test's t.TempDir().
	if err != nil || string(data) != string(payload) {
		t.Fatalf("got=%q err=%v", data, err)
	}
}
