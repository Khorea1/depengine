package state

import (
	"strings"
	"testing"
)

func TestInstallAttemptPersistenceAndValidation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	locked, err := LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().InstallAttempts = map[string]InstallAttempt{
		"probe": {Method: "npm", MethodKind: "npm", StartedAt: "2026-11-23T00:00:00Z"},
	}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.InstallAttempts["probe"]; got.Method != "npm" || got.MethodKind != "npm" {
		t.Fatalf("persisted attempt: %+v", got)
	}
	loaded.InstallAttempts["broken"] = InstallAttempt{Method: "", MethodKind: "npm"}
	if err := Save(loaded); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("accepted invalid attempt: %v", err)
	}
}
