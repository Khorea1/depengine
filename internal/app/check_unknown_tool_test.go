package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCheckSchema(t *testing.T) string {
	t.Helper()
	schemaPath := filepath.Join(t.TempDir(), "schema.toml")
	body := "schema_version = 1\n\n[tools.demo.http]\nurl = \"https://example.test/demo\"\nchecksum = \"sha256:" + strings.Repeat("a", 64) + "\"\n"
	if err := os.WriteFile(schemaPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return schemaPath
}

func TestCheckUnknownToolIsAUsageError(t *testing.T) {
	schemaPath := writeCheckSchema(t)
	manifest, noManifest, format, live := "", true, "text", false
	err := runCheck(context.Background(), checkOptions{toolName: "nope", schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, format: &format, live: &live, catalog: nil})
	if code := requireExitCode(t, err); code != 2 {
		t.Fatalf("exit code = %d, want 2 (a mistyped tool is not an unsatisfied tool)", code)
	}
}

func TestCheckUnknownToolJSONEmitsErrorEnvelopeWithAvailableTools(t *testing.T) {
	schemaPath := writeCheckSchema(t)
	manifest, noManifest, format, live := "", true, "json", false
	var err error
	out := captureStdout(t, func() {
		err = runCheck(context.Background(), checkOptions{toolName: "nope", schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, format: &format, live: &live, catalog: nil})
	})
	if code := requireExitCode(t, err); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	var envelope struct {
		Command string `json:"command"`
		Data    struct {
			Errors []struct {
				Code    string `json:"code"`
				Field   string `json:"field"`
				Message string `json:"message"`
			} `json:"errors"`
		} `json:"data"`
	}
	if unmarshalErr := json.Unmarshal([]byte(out), &envelope); unmarshalErr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", unmarshalErr, out)
	}
	if envelope.Command != "check" {
		t.Fatalf("command = %q, want check", envelope.Command)
	}
	findings := envelope.Data.Errors
	if len(findings) != 1 || findings[0].Code != "E_TOOL_NOT_FOUND" || findings[0].Field != "tool" {
		t.Fatalf("errors = %+v, want one E_TOOL_NOT_FOUND finding on tool:\n%s", findings, out)
	}
	if !strings.Contains(findings[0].Message, "demo") {
		t.Fatalf("message does not list available tools: %q", findings[0].Message)
	}
}
