package state

import (
	"github.com/Khorea1/depengine/internal/config"
	"testing"
)

func TestDescriptionDoesNotChangeInstallationDefinition(t *testing.T) {
	tool := &config.Tool{Name: "demo"}
	before, desired := DefinitionHash(tool), DesiredStateHash(tool)
	tool.Description = "A documentation-only change"
	if DefinitionHash(tool) != before || DesiredStateHash(tool) != desired {
		t.Fatal("description changed install intent")
	}
}
