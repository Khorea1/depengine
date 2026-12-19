package config_test

import (
	"github.com/Khorea1/depengine/internal/config"
	"testing"
)

func TestNativeTrueIsOneDeclaration(t *testing.T) {
	for _, extra := range []string{"", "\napt = \"alternate\"", "\ncargo = true"} {
		s, err := config.ParseProjectSchemaBytes("schema.toml", []byte("schema_version=1\n[tools.demo]\nnative=true"+extra), nil)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, m := range s.Tools["demo"].Methods {
			if m.Kind == "native" {
				n++
				if m.Inferred || m.Config["pkg"] != "demo" {
					t.Errorf("unexpected native intent: %+v", m)
				}
			}
		}
		if n != 1 {
			t.Errorf("%q: got %d native candidates", extra, n)
		}
	}
}
