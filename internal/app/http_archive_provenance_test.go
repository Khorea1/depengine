package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Khorea1/depengine/internal/state"
)

// An archive's checksum authenticates the downloaded bytes, not an extracted
// file. Two project schemas that declare the same tool with different pinned
// archives must not let the second schema rewrite the first schema's tracked
// state merely because the entrypoint is present.
func TestFrozenArchiveFromAnotherSchemaCannotRelabelTrackedState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	// Paths outside HOME default to elevation even when sudo_required=false.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	payloadA := tarGz(t, "demo", "payload A")
	payloadB := tarGz(t, "demo", "payload B")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/a/demo.tar.gz":
			_, _ = w.Write(payloadA)
		case "/b/demo.tar.gz":
			_, _ = w.Write(payloadB)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := filepath.Join(home, "opt", "demo")
	binDir := filepath.Join(home, "bin")
	checksumA := checksumOf(payloadA)
	checksumB := checksumOf(payloadB)
	schemaA := writeArchiveSchema(t, srv.URL+"/a/demo.tar.gz", checksumA, root, binDir)
	schemaB := writeArchiveSchema(t, srv.URL+"/b/demo.tar.gz", checksumB, root, binDir)
	runTestUpdate(t, schemaA, "")
	runTestUpdate(t, schemaB, "")
	requests.Store(0)

	if err := installFrozen(t, schemaA); err != nil {
		t.Fatalf("install schema A: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("schema A downloads = %d, want 1", got)
	}
	requests.Store(0)

	if err := installFrozen(t, schemaB); err == nil {
		t.Fatal("install accepted a different pinned archive over tracked state")
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("schema B downloaded %d archives; provenance must be refused before download", got)
	}
	current, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	tracked, ok := current.Tools["demo"]
	if !ok {
		t.Fatal("tracked installation disappeared")
	}
	if got, _ := tracked.Config["checksum"].(string); got != checksumA {
		t.Fatalf("tracked checksum = %q, want schema A's %q", got, checksumA)
	}
	installed, err := os.ReadFile(filepath.Join(root, "demo")) // #nosec G304 -- root is the test-owned extraction destination.
	if err != nil || string(installed) != "payload A" {
		t.Fatalf("installed payload = %q, %v; want schema A's bytes", installed, err)
	}
}

func writeArchiveSchema(t *testing.T, url, checksum, root, binDir string) string {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.toml")
	contents := fmt.Sprintf("schema_version = 1\n[tools.demo]\nmethod_only = [\"http\"]\nhttp = {url = %q, checksum = %q, extract_to = %q, link_dir = %q, entrypoints = {demo = \"demo\"}, sudo_required = false}\n", url, checksum, root, binDir)
	if err := os.WriteFile(schema, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return schema
}

func installFrozen(t *testing.T, schema string) error {
	t.Helper()
	cmd := newInstallCmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	for key, value := range map[string]string{"schema": schema, "no-catalog": "true", "no-manifest": "true", "frozen-lockfile": "true", "quiet": "true"} {
		if err := cmd.Flags().Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	return cmd.ExecuteContext(context.Background())
}

func checksumOf(payload []byte) string {
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func tarGz(t *testing.T, name, contents string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(contents))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(contents)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
