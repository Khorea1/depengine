package exec

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	// Isolate the per-user host registry and temp-backed state fallbacks from
	// other test processes and from the developer's real directories.
	if os.Getenv("DEPENGINE_TEST_TMPDIR") != "" {
		os.Exit(m.Run())
	}
	temp, err := os.MkdirTemp("", "depengine-exec-test-")
	if err == nil {
		_ = os.Setenv("TMPDIR", temp)
		_ = os.Setenv("DEPENGINE_TEST_TMPDIR", temp)
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(temp, "config"))
	}
	code := m.Run()
	if temp != "" {
		_ = os.RemoveAll(temp)
	}
	os.Exit(code)
}
