package state

import (
	"strings"
	"testing"
)

func TestObservedOnlyStateRoundTripAndArchiveOwnershipInvariant(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	state := &State{Version: CurrentVersion, Tools: map[string]ToolState{"demo": {Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "demo"}}}}
	if err := Save(state); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !loaded.Tools["demo"].ObservedOnly {
		t.Fatal("lost observed_only provenance on round-trip")
	}
	external := loaded.Tools["demo"]
	external.OwnsArchivePayload = true
	loaded.Tools["demo"] = external
	if err := Save(loaded); err == nil || !strings.Contains(err.Error(), "archive payload ownership") {
		t.Fatalf("accepted external owner claim: %v", err)
	}
}
