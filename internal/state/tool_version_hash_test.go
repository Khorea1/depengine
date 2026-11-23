package state

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestToolVersionChangesDesiredHashWithoutMutatingMethodConfig(t *testing.T) {
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "npm", Config: map[string]any{"pkg": "demo"}}}}
	original := DesiredStateHash(tool)
	tool.Version = "1.2.3"
	if original == DesiredStateHash(tool) || original == DefinitionHash(tool) {
		t.Fatal("tool-wide exact version must participate in definition and desired-state fingerprints")
	}
	if tool.Methods[0].Config["version"] != nil {
		t.Fatal("fingerprinting should not mutate method config")
	}
}
