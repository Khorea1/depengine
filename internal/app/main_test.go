package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	InitAdapters()
	// The per-user host registry and host mutation lock live under the
	// platform config directory, while temp-backed state uses the user cache.
	// Give this test process one private tree for both on every OS so package
	// runs cannot see each other's roots (or the developer's real ones).
	if os.Getenv("DEPENGINE_TEST_TMPDIR") != "" {
		os.Exit(m.Run())
	}
	temp, err := os.MkdirTemp("", "depengine-app-test-")
	if err == nil {
		_ = os.Setenv("TMPDIR", temp)
		_ = os.Setenv("DEPENGINE_TEST_TMPDIR", temp)
		_ = os.Setenv("HOME", temp)        // macOS os.UserConfigDir/os.UserCacheDir
		_ = os.Setenv("USERPROFILE", temp) // Windows os.UserHomeDir
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(temp, "config"))
		_ = os.Setenv("APPDATA", filepath.Join(temp, "config"))     // Windows os.UserConfigDir
		_ = os.Setenv("LOCALAPPDATA", filepath.Join(temp, "cache")) // Windows os.UserCacheDir
	}
	code := m.Run()
	if temp != "" {
		_ = os.RemoveAll(temp)
	}
	os.Exit(code)
}

func TestCommandReturnsTypedExitErrorWithoutTerminatingProcess(t *testing.T) {
	cmd := newGraphCmd()
	cmd.SetArgs([]string{"--format", "invalid"})
	err := cmd.Execute()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 2 {
		t.Fatalf("Execute() error = %v, want ExitError code 2", err)
	}
}

func TestGraphCmdRejectsNegativeWidth(t *testing.T) {
	cmd := newGraphCmd()
	cmd.SetArgs([]string{"--format", "graph", "--width=-1"})
	err := cmd.Execute()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 2 {
		t.Fatalf("Execute() error = %v, want ExitError code 2", err)
	}
}

func TestGraphCmdAllowsUnusedWidthForOtherFormats(t *testing.T) {
	dir := t.TempDir()
	schemaPath := filepath.Join(dir, "schema.toml")
	if err := os.WriteFile(schemaPath, []byte("schema_version = 1\n\n[tools.bat]\nnative = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out := runCommand(t, "graph", nil,
		"--schema", schemaPath, "--no-manifest", "--format", "text", "--width=-1")
	if code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
}

func TestGraphFormatGraphRendersTerminalDiagram(t *testing.T) {
	dir := t.TempDir()
	schema := "schema_version = 1\n\n" +
		"[tools.bat]\nnative = true\nrequires = [\"ctpv\"]\n\n" +
		"[tools.ctpv]\nnative = true\n\n" +
		"[tools.unzip]\nnative = true\n"
	schemaPath := filepath.Join(dir, "schema.toml")
	if err := os.WriteFile(schemaPath, []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out := runCommand(t, "graph", nil,
		"--schema", schemaPath, "--no-manifest", "--format", "graph", "--width", "40")
	if code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "ctpv") || !strings.Contains(out, "bat") || !strings.Contains(out, "▶") {
		t.Errorf("expected the requires edge as a diagram arrow, output:\n%s", out)
	}
	if !strings.Contains(out, "isolated:\nunzip") {
		t.Errorf("expected unzip in the isolated list, output:\n%s", out)
	}
}

func TestConfirmationAccepted(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input string
		want  bool
	}{
		{name: "yes", input: "yes\n", want: true},
		{name: "uppercase y", input: " Y \n", want: true},
		{name: "no", input: "no\n", want: false},
		{name: "empty", input: "\n", want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := confirmationAccepted(strings.NewReader(tt.input)); got != tt.want {
				t.Fatalf("confirmationAccepted(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
