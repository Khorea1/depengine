package app

import (
	"context"
	"encoding/json"
	"testing"
)

func TestStatusJSONEmptyStateEmitsOneEnvelope(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	manifest, noManifest, format := "", true, "json"
	orphans, quiet := false, false
	schema := ""

	var err error
	out := captureStdout(t, func() {
		err = runStatus(context.Background(), &schema, &manifest, &noManifest, &format, &orphans, &quiet, nil)
	})
	if err != nil {
		t.Fatalf("runStatus() error = %v, want success for an empty state", err)
	}
	var envelope struct {
		Command string          `json:"command"`
		Data    json.RawMessage `json:"data"`
	}
	if unmarshalErr := json.Unmarshal([]byte(out), &envelope); unmarshalErr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", unmarshalErr, out)
	}
	if envelope.Command != "status" {
		t.Fatalf("command = %q, want status", envelope.Command)
	}
	var data []toolStatus
	if unmarshalErr := json.Unmarshal(envelope.Data, &data); unmarshalErr != nil {
		t.Fatalf("data is not a status list: %v\n%s", unmarshalErr, envelope.Data)
	}
	if len(data) != 0 {
		t.Fatalf("data = %+v, want an empty list", data)
	}
}
