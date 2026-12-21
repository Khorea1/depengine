package bundle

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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/plan"
)

// evalTempDir resolves the platform temp root so bundle path validation does
// not reject a symlinked ancestor such as macOS /var -> /private/var.
func evalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve temp dir: %v", err)
	}
	return resolved
}

func TestExportAndOpenVerifiesLockedPayload(t *testing.T) {
	payload := []byte("locked artifact")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	doc := plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{
		{
			Tool: plan.ToolIdentity{Name: "demo"}, Candidate: plan.CandidateIdentity{Method: "http"},
			Identity: plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL + "/demo", Checksum: checksum}}},
		},
		{
			Tool: plan.ToolIdentity{Name: "other"}, Candidate: plan.CandidateIdentity{Method: "http"},
			Identity: plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL + "/demo", Checksum: checksum}}},
		},
	}}
	root := filepath.Join(evalTempDir(t), "bundle")
	if err := Export(root, doc); err != nil {
		t.Fatal(err)
	}
	entries, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Checksum != checksum || entries[1].Checksum != checksum {
		t.Fatalf("entries = %#v", entries)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(entries[0].Payload)), []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err == nil {
		t.Fatal("Open accepted corrupt payload")
	}
}

func TestArtifactEntriesRejectsUnverifiableOrSignedArtifact(t *testing.T) {
	for _, artifact := range []plan.LockedArtifact{
		{URL: "https://example.test/tool"},
		{URL: "https://example.test/tool", Checksum: "sha256:" + string(make([]byte, 64)), SignatureURL: "https://example.test/tool.sig"},
	} {
		doc := plan.LockDocument{Entries: []plan.LockProjection{{Tool: plan.ToolIdentity{Name: "demo"}, Candidate: plan.CandidateIdentity{Method: "http"}, Identity: plan.LockIdentity{Artifacts: []plan.LockedArtifact{artifact}}}}}
		if _, err := ArtifactEntries(doc); err == nil {
			t.Fatalf("ArtifactEntries accepted unsupported artifact %+v", artifact)
		}
	}
}

func TestOpenRejectsUnreferencedPayload(t *testing.T) {
	payload := []byte("payload")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	doc := plan.LockDocument{Entries: []plan.LockProjection{{
		Tool:      plan.ToolIdentity{Name: "demo"},
		Candidate: plan.CandidateIdentity{Method: "http"},
		Identity:  plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: "https://example.test/demo", Checksum: checksum}}},
	}}}
	root := filepath.Join(t.TempDir(), "bundle")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "payloads"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "payloads", strings.TrimPrefix(checksum, "sha256:")), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "payloads", "unreferenced"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := ArtifactEntries(doc)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(manifest{Version: formatVersion, Snapshot: SnapshotDeclaration, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err == nil {
		t.Fatal("Open accepted unreferenced payload")
	}
}

func TestExportFailsWhenResponseHeadersStall(t *testing.T) {
	t.Setenv("DEPENGINE_DOWNLOAD_HEADER_TIMEOUT", "100ms")
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		server.Close()
	}()
	checksum := "sha256:" + strings.Repeat("a", 64)
	doc := plan.LockDocument{Entries: []plan.LockProjection{{
		Tool:      plan.ToolIdentity{Name: "demo"},
		Candidate: plan.CandidateIdentity{Method: "http"},
		Identity:  plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL, Checksum: checksum}}},
	}}}
	root := filepath.Join(t.TempDir(), "bundle")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	err := ExportContext(ctx, root, doc)
	if err == nil {
		t.Fatal("ExportContext accepted a server that never sends headers")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("export took %s, want the configured header limit", elapsed)
	}
	if !strings.Contains(err.Error(), "download demo/http") {
		t.Fatalf("error does not name the stalled artifact: %v", err)
	}
	if _, statErr := os.Lstat(root); !os.IsNotExist(statErr) {
		t.Fatalf("export destination still exists after failure: %v", statErr)
	}
}

func TestExportFailsWhenBodyStalls(t *testing.T) {
	t.Setenv("DEPENGINE_DOWNLOAD_IDLE_TIMEOUT", "100ms")
	payload := []byte("partial payload")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)*2))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		server.Close()
	}()
	doc := plan.LockDocument{Entries: []plan.LockProjection{{
		Tool:      plan.ToolIdentity{Name: "demo"},
		Candidate: plan.CandidateIdentity{Method: "http"},
		Identity:  plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL, Checksum: checksum}}},
	}}}
	root := filepath.Join(t.TempDir(), "bundle")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	err := ExportContext(ctx, root, doc)
	if err == nil {
		t.Fatal("ExportContext accepted a body that stopped mid-transfer")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("export only stopped at the test deadline, not the idle limit: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("export took %s, want the configured idle limit", elapsed)
	}
	if !strings.Contains(err.Error(), "stalled") {
		t.Fatalf("error does not report a stalled transfer: %v", err)
	}
	if _, statErr := os.Lstat(root); !os.IsNotExist(statErr) {
		t.Fatalf("export destination still exists after failure: %v", statErr)
	}
}

func TestExportRejectsOversizedPayloadAndRemovesOutput(t *testing.T) {
	t.Setenv("DEPENGINE_DOWNLOAD_MAX_BYTES", "8")
	payload := []byte("larger-than-limit")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	doc := plan.LockDocument{Entries: []plan.LockProjection{{
		Tool:      plan.ToolIdentity{Name: "demo"},
		Candidate: plan.CandidateIdentity{Method: "http"},
		Identity:  plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL, Checksum: checksum}}},
	}}}
	root := filepath.Join(t.TempDir(), "bundle")
	if err := Export(root, doc); err == nil {
		t.Fatal("Export accepted oversized response")
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("export destination still exists after failure: %v", err)
	}
}

// Ratified 2026-12-21: bundle export is a snapshot of the lock projection,
// not reconciled against the current target, and the manifest must declare
// that. The declaration is a new manifest field, so the format bumps to
// version 2; version 1 bundles (no declaration) remain readable, and a
// version 2 manifest without the declaration is rejected.
func TestExportDeclaresSnapshotInManifest(t *testing.T) {
	payload := []byte("locked artifact")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	doc := plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{
		{
			Tool: plan.ToolIdentity{Name: "demo"}, Candidate: plan.CandidateIdentity{Method: "http"},
			Identity: plan.LockIdentity{Artifacts: []plan.LockedArtifact{{URL: server.URL + "/demo", Checksum: checksum}}},
		},
	}}
	root := filepath.Join(evalTempDir(t), "bundle")
	if err := Export(root, doc); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "manifest.json")) // #nosec G304 -- root is the test-created bundle directory.
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("manifest is not JSON: %v", err)
	}
	if decoded["version"] != float64(2) {
		t.Fatalf("manifest version = %v, want 2 (snapshot declaration bump)", decoded["version"])
	}
	snapshot, _ := decoded["snapshot"].(string)
	if !strings.Contains(snapshot, "snapshot") || !strings.Contains(snapshot, "not reconciled") {
		t.Fatalf("manifest snapshot declaration = %q, want it to name snapshot and non-reconciliation", snapshot)
	}
	if _, err := Open(root); err != nil {
		t.Fatalf("Open rejected exported bundle: %v", err)
	}
}

func TestOpenAcceptsLegacyV1AndRejectsV2WithoutSnapshotDeclaration(t *testing.T) {
	payload := []byte("payload")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	entries := []Entry{{Tool: "demo", Method: "http", URL: "https://example.test/demo", Checksum: checksum, Payload: "payloads/" + strings.TrimPrefix(checksum, "sha256:")}}

	writeBundle := func(t *testing.T, manifestJSON string) string {
		t.Helper()
		root := filepath.Join(evalTempDir(t), "bundle")
		if err := os.MkdirAll(filepath.Join(root, "payloads"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "payloads", strings.TrimPrefix(checksum, "sha256:")), payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifestJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		return root
	}
	entriesJSON, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}

	legacy := writeBundle(t, `{"version":1,"entries":`+string(entriesJSON)+`}`)
	if _, err := Open(legacy); err != nil {
		t.Fatalf("Open rejected legacy version 1 bundle: %v", err)
	}

	undeclared := writeBundle(t, `{"version":2,"entries":`+string(entriesJSON)+`}`)
	if _, err := Open(undeclared); err == nil {
		t.Fatal("Open accepted version 2 bundle without snapshot declaration")
	}
}
