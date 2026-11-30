package state

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestOptionalDependenciesStateFingerprint(t *testing.T) {
	parse := func(body string) *config.Tool {
		t.Helper()
		s, err := config.ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n"+body), nil)
		if err != nil {
			t.Fatal(err)
		}
		return s.Tools["owner"]
	}
	base := parse(`[tools.owner]
native = true`)
	disabled := parse(`[tools.owner]
native = true
optional_requires = ["extra"]
requires_when = { extra = { os = ["linux"] } }`)
	selected := parse(`[defaults]
optional_dependencies = ["extra"]
[tools.owner]
native = true
optional_requires = ["extra"]
requires_when = { extra = { os = ["linux"] } }`)
	mandatory := parse(`[tools.owner]
native = true
requires = ["extra"]
requires_when = { extra = { os = ["linux"] } }`)
	if DesiredStateHash(base) != DesiredStateHash(disabled) || DefinitionHash(base) != DefinitionHash(disabled) {
		t.Fatal("disabled optional edge changed fingerprint")
	}
	if DesiredStateHash(selected) != DesiredStateHash(base) || DesiredStateHash(selected) == DesiredStateHash(mandatory) {
		t.Fatal("selection must not change installed identity; mandatory requirements still do")
	}
	if DefinitionHash(selected) != DefinitionHash(mandatory) {
		t.Fatal("audit hash must reflect active edges")
	}
}
