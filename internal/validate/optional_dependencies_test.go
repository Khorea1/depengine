package validate

import (
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestOptionalDependenciesValidateOnlySelectedEdges(t *testing.T) {
	for _, tc := range []struct {
		selection string
		want      ErrorCode
	}{
		{`[]`, ""},
		{`["missing"]`, ErrDanglingRef},
		{`["b"]`, ErrCycle},
	} {
		s, err := config.ParseProjectSchemaBytes("schema.toml", []byte(`schema_version = 1
[defaults]
optional_dependencies = `+tc.selection+`
[tools.a]
optional_requires = ["b", "missing"]
[tools.b]
dependency_only = true
requires = ["a"]
`), nil)
		if err != nil {
			t.Fatal(err)
		}
		r := ValidateSchema(s, nil)
		if tc.want == "" {
			if r.HasErrors() {
				t.Fatalf("disabled edges: %v", r.Errors)
			}
			continue
		}
		found := false
		for _, err := range r.Errors {
			found = found || err.Code == tc.want
		}
		if !found {
			t.Fatalf("%s: errors %v, want %s", tc.selection, r.Errors, tc.want)
		}
	}
}
