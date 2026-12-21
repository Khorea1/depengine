package app

import (
	"bytes"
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

	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
)

// executeBundleExport runs the real command tree with captured streams so
// tests observe the same exit code and output contract as the CLI.
func executeBundleExport(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := newRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(append([]string{"bundle", "export"}, args...))
	err := cmd.Execute()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("bundle export returned an untyped error: %v", err)
	}
	return exitErr.Code, stdout.String(), stderr.String()
}

func writeBundleExportLock(t *testing.T, path, artifactURL, checksum string) {
	t.Helper()
	p := plan.New("demo", "http", true)
	p.Identity.Version = "1.0.0"
	p.Artifacts = []plan.Artifact{{URL: artifactURL, Checksum: checksum}}
	doc, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{p})
	if err != nil {
		t.Fatalf("build lock document: %v", err)
	}
	lk, err := lock.NewUniversal(doc, nil, nil)
	if err != nil {
		t.Fatalf("new universal lock: %v", err)
	}
	if err := lock.Save(path, lk); err != nil {
		t.Fatalf("save lock: %v", err)
	}
}

func TestBundleExportRequiresOutputBeforeReadingLock(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "broken.lock")
	if err := os.WriteFile(lockPath, []byte("not a lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := executeBundleExport(t, "--lock", lockPath)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "--output is required") {
		t.Fatalf("stderr does not name the missing flag: %q", stderr)
	}
	if strings.Contains(stderr, "load lockfile") {
		t.Fatalf("command read the lock before validating usage: %q", stderr)
	}
	if stdout != "" {
		t.Fatalf("human error contaminated stdout: %q", stdout)
	}
}

func TestBundleExportMissingOutputEmitsJSONEnvelope(t *testing.T) {
	code, stdout, stderr := executeBundleExport(t, "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty with --json", stderr)
	}
	var envelope struct {
		Version int        `json:"version"`
		Command string     `json:"command"`
		Data    jsonOutput `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("stdout is not one JSON envelope: %v (%q)", err, stdout)
	}
	if envelope.Version != machineOutputVersion || envelope.Command != "bundle export" {
		t.Fatalf("envelope = %+v, want version %d and command bundle export", envelope, machineOutputVersion)
	}
	if len(envelope.Data.Errors) != 1 {
		t.Fatalf("errors = %+v, want one entry", envelope.Data.Errors)
	}
	if envelope.Data.Errors[0].Code != "E_REQUIRED_FIELD" || envelope.Data.Errors[0].Field != "output" {
		t.Fatalf("error = %+v, want E_REQUIRED_FIELD on output", envelope.Data.Errors[0])
	}
}

func TestBundleExportClassifiesMissingLockAsRuntimeFailure(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := executeBundleExport(t,
		"--lock", filepath.Join(dir, "absent.lock"),
		"--output", filepath.Join(dir, "bundle"),
	)
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if !strings.Contains(stderr, "lock") {
		t.Fatalf("stderr does not explain the lock failure: %q", stderr)
	}
}

func TestBundleExportClassifiesInvalidLockAsRuntimeFailure(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "invalid.lock")
	if err := os.WriteFile(lockPath, []byte("not a lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := executeBundleExport(t,
		"--lock", lockPath,
		"--output", filepath.Join(dir, "bundle"),
	)
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if !strings.Contains(stderr, "load lockfile") {
		t.Fatalf("stderr does not explain the lock failure: %q", stderr)
	}
}

func TestBundleExportClassifiesTransferFailureAsRuntimeFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	url := server.URL + "/demo"
	server.Close()

	dir := t.TempDir()
	lockPath := filepath.Join(dir, "depengine.lock")
	checksum := "sha256:" + strings.Repeat("a", 64)
	writeBundleExportLock(t, lockPath, url, checksum)
	outDir := filepath.Join(dir, "bundle")
	code, _, stderr := executeBundleExport(t, "--lock", lockPath, "--output", outDir)
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if !strings.Contains(stderr, "download demo/http") {
		t.Fatalf("stderr does not name the failed transfer: %q", stderr)
	}
	if _, err := os.Lstat(outDir); !os.IsNotExist(err) {
		t.Fatalf("partial bundle left behind after transfer failure: %v", err)
	}
}

func TestBundleExportDeprecationNotice(t *testing.T) {
	code, stdout, stderr := executeBundleExport(t)
	if code != 2 {
		t.Fatalf("text mode exit = %d, want 2; stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "warning: depengine bundle export is deprecated") {
		t.Fatalf("missing deprecation notice: %q", stderr)
	}
	if strings.Contains(stdout, "warning:") {
		t.Fatalf("deprecation notice leaked to stdout: %q", stdout)
	}

	code, stdout, stderr = executeBundleExport(t, "--format=json")
	if code != 2 {
		t.Fatalf("json mode exit = %d, want 2; stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "warning: depengine") {
		t.Fatalf("machine output received a human warning: %q", stderr)
	}

	code, stdout, _ = executeBundleExport(t, "--help")
	if code != 0 || !strings.Contains(stdout, "Deprecated:") {
		t.Fatalf("help: code=%d stdout=%q", code, stdout)
	}
}

// Ratified 2026-12-21: bundle export output names the snapshot declaration
// in both text and JSON modes.
func TestBundleExportDeclaresSnapshot(t *testing.T) {
	payload := []byte("locked artifact")
	digest := sha256.Sum256(payload)
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()

	dir := t.TempDir()
	lockPath := filepath.Join(dir, "depengine.lock")
	writeBundleExportLock(t, lockPath, server.URL+"/demo", checksum)

	code, stdout, stderr := executeBundleExport(t, "--lock", lockPath, "--output", filepath.Join(dir, "bundle-json"), "--format=json")
	if code != 0 {
		t.Fatalf("json export exit = %d; stdout=%q stderr=%q", code, stdout, stderr)
	}
	var envelope struct {
		Data struct {
			Snapshot string `json:"snapshot"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("stdout is not one JSON envelope: %v (%q)", err, stdout)
	}
	if !strings.Contains(envelope.Data.Snapshot, "snapshot") || !strings.Contains(envelope.Data.Snapshot, "not reconciled") {
		t.Fatalf("json snapshot declaration = %q, want it to name snapshot and non-reconciliation", envelope.Data.Snapshot)
	}

	code, stdout, stderr = executeBundleExport(t, "--lock", lockPath, "--output", filepath.Join(dir, "bundle-text"))
	if code != 0 {
		t.Fatalf("text export exit = %d; stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "snapshot") || !strings.Contains(stdout, "not reconciled") {
		t.Fatalf("text output does not declare snapshot: %q", stdout)
	}
}
