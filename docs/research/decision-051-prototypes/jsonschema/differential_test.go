package schemaprobe

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/validate"
	"github.com/pelletier/go-toml/v2"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
)

var root = "../../../.."

func TestOriginalSchemaCompilationFails(t *testing.T) {
	c := jsonschema.NewCompiler()
	f, err := os.Open(root + "/schema/depengine.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := c.AddResource("original.json", f); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Compile("original.json"); err == nil {
		t.Fatal("original schema unexpectedly compiled")
	}
}
func TestDifferential(t *testing.T) {
	c := jsonschema.NewCompiler()
	data, err := os.ReadFile(root + "/schema/depengine.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(`\\u00`), []byte(`\\x`))
	if err = c.AddResource("schema.json", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := []struct{ name, body string }{
		{"empty", ``},
		{"minimal", "schema_version = 1\n[tools]\n"},
		{"missing-version", "[tools]\n"},
		{"wrong-version", "schema_version = 2\n[tools]\n"},
		{"string-version", "schema_version = '1'\n[tools]\n"},
		{"unknown-root", "schema_version = 1\nunknown = true\n[tools]\n"},
		{"native-string", "schema_version = 1\n[tools]\ngit = { native = 'git' }\n"},
		{"unknown-method", "schema_version = 1\n[tools]\ngit = { bogus = 'git' }\n"},
		{"http-url", "schema_version = 1\n[tools.git.http]\nurl='https://example.test/bin'\n"},
		{"http-not-url", "schema_version = 1\n[tools.git.http]\nurl='not a url'\n"},
		{"http-empty-url", "schema_version = 1\n[tools.git.http]\nurl=''\n"},
		{"cargo-rev-without-git", "schema_version = 1\n[tools.git.cargo]\ncrate='thing'\nrev='abc'\n"},
		{"missing-dependency", "schema_version = 1\n[tools.a]\nrequires=['missing']\n"},
		{"cycle", "schema_version = 1\n[tools.a]\nrequires=['b']\n[tools.b]\nrequires=['a']\n"},
		{"unknown-field", "schema_version = 1\n[tools.git]\nunknown_field = true\n"},
		{"duplicate-toml-key", "schema_version = 1\nschema_version = 1\n[tools]\n"},
		{"date-for-version", "schema_version = 1979-05-27\n[tools]\n"},
		{"wrong-tools-type", "schema_version = 1\ntools = []\n"},
	}
	expected := map[string][2]bool{"empty": {false, false}, "minimal": {true, true}, "missing-version": {false, false}, "wrong-version": {false, false}, "string-version": {false, false}, "unknown-root": {false, false}, "native-string": {true, true}, "unknown-method": {true, false}, "http-url": {true, true}, "http-not-url": {false, true}, "http-empty-url": {false, false}, "cargo-rev-without-git": {false, false}, "missing-dependency": {false, true}, "cycle": {false, true}, "unknown-field": {true, false}, "duplicate-toml-key": {false, false}, "date-for-version": {false, false}, "wrong-tools-type": {false, false}}
	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			p, pe := config.ParseProjectSchema(path, nil)
			var ve error
			if pe == nil {
				r := validate.ValidateSchema(p, nil)
				if r.HasErrors() {
					ve = fmtError(r.Errors)
				}
			}
			var raw map[string]any
			te := toml.Unmarshal([]byte(tc.body), &raw)
			var se error
			if te == nil {
				b, e := json.Marshal(raw)
				if e != nil {
					t.Fatal(e)
				}
				var v any
				if e = json.NewDecoder(bytes.NewReader(b)).Decode(&v); e != nil {
					t.Fatal(e)
				}
				se = s.Validate(v)
			}
			t.Logf("parse=%v validate=%v TOML=%v jsonschema=%v", pe, ve, te, se)
			got := [2]bool{pe == nil && ve == nil, te == nil && se == nil}
			if got != expected[tc.name] {
				t.Errorf("runtime/schema acceptance=%v want %v", got, expected[tc.name])
			}
		})
	}
}
func TestExampleDocuments(t *testing.T) {
	data, err := os.ReadFile(root + "/schema/depengine.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(`\\u00`), []byte(`\\x`))
	c := jsonschema.NewCompiler()
	if err = c.AddResource("schema.json", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		parse func(string, map[string]string) (*config.Schema, error)
	}{{"schema.example.toml", config.ParseProjectSchema}, {"manifest.example.toml", config.ParseManifest}} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name)
			if _, err := tc.parse(path, nil); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err = toml.Unmarshal(data, &raw); err != nil {
				t.Fatal(err)
			}
			data, err = json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			var v any
			if err = json.Unmarshal(data, &v); err != nil {
				t.Fatal(err)
			}
			if err = s.Validate(v); err != nil {
				t.Fatalf("adapted schema rejects example: %v", err)
			}
		})
	}
}

type fmtError []validate.ValidationError

func (e fmtError) Error() string { return "semantic validation failed" }
