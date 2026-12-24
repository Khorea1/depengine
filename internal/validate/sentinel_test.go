package validate

import (
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

// B0 sentinels (dep-1a5), promoted from the lowering baseline gap: the
// TOML oracle parses these declarations, but effective-schema
// validation -- the gate project loading runs -- rejects them on any
// host. A future Lua lowering validator inherits the same rules by
// construction instead of re-deriving them.
func TestSentinelValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string // want: substring of an error; "" = valid
	}{
		{"unknown-manager", "schema_version=1\n[tools.fd]\ncandidates=[{kind=\"native\",config={pkg_overrides={pacamn=\"fd\"}}}]\ncandidate_order=[{kind=\"native\"}]\n", "unknown native manager \"pacamn\""},
		{"clan-name-manager", "schema_version=1\n[tools.fd]\ncandidates=[{kind=\"native\",config={pkg=\"fd\",pkg_overrides={arch=\"fd-find\"}}}]\ncandidate_order=[{kind=\"native\"}]\n", "unknown native manager \"arch\""},
		{"go-without-pkg", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"go\",config={}}]\ncandidate_order=[{kind=\"go\"}]\n", "go method for tool \"x\" requires a pkg"},
		{"empty-pkg-overrides", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"native\",config={pkg_overrides={}}}]\ncandidate_order=[{kind=\"native\"}]\n", "empty pkg_overrides with no pkg"},
		{"alternative-managers", "schema_version=1\n[tools.fd]\ncandidates=[{kind=\"native\",config={pkg_overrides={pkg=\"fd\",choco=\"fd\",scoop=\"fd\",port=\"fd\",winget=\"fd\"}}}]\ncandidate_order=[{kind=\"native\"}]\n", ""},
		{"known-manager", "schema_version=1\n[tools.fd]\ncandidates=[{kind=\"native\",config={pkg_overrides={pacman=\"fd\",apt=\"fd-find\"}}}]\ncandidate_order=[{kind=\"native\"}]\n", ""},
		{"go-with-pkg", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"go\",config={pkg=\"example.org/x\"}}]\ncandidate_order=[{kind=\"go\"}]\n", ""},
		{"empty-overrides-with-pkg", "schema_version=1\n[tools.x]\ncandidates=[{kind=\"native\",config={pkg=\"x\",pkg_overrides={}}}]\ncandidate_order=[{kind=\"native\"}]\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := config.ParseProjectSchemaBytes(tc.name+".toml", []byte(tc.body), nil)
			if err != nil {
				t.Fatalf("parse rejected (sentinels are validation, not parse): %v", err)
			}
			result := ValidateSchema(schema, nil)
			if tc.want == "" {
				if result.HasErrors() {
					t.Fatalf("valid control rejected: %v", result.Errors)
				}
				return
			}
			for _, verr := range result.Errors {
				if strings.Contains(verr.Message, tc.want) {
					return
				}
			}
			t.Fatalf("errors = %v, want one containing %q", result.Errors, tc.want)
		})
	}
}
