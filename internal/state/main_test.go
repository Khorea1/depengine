package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	// Keep the per-user host registry and temp-root fallbacks inside one
	// process-private tree instead of the developer's real temp directory.
	if os.Getenv("DEPENGINE_TEST_TMPDIR") != "" {
		os.Exit(m.Run())
	}
	temp, err := os.MkdirTemp("", "depengine-state-test-")
	if err == nil {
		_ = os.Setenv("TMPDIR", temp)
		_ = os.Setenv("DEPENGINE_TEST_TMPDIR", temp)
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(temp, "config"))
		_ = os.Setenv("APPDATA", filepath.Join(temp, "config")) // Windows os.UserConfigDir
	}
	code := m.Run()
	if temp != "" {
		_ = os.RemoveAll(temp)
	}
	os.Exit(code)
}
