package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	// Keep the per-user host registry, host mutation lock and temp-root
	// fallbacks inside one process-private tree instead of the developer's
	// real directories.
	if os.Getenv("DEPENGINE_TEST_TMPDIR") != "" {
		os.Exit(m.Run())
	}
	temp, err := os.MkdirTemp("", "depengine-state-test-")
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
