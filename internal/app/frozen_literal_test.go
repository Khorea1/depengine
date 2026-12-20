package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrozenLiteralDrift(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "schema.toml")
	write := func(sum string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(`schema_version=1
[tools.demo.http]
url="https://example.org/demo"
checksum="sha256:`+sum+`"
`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Repeat("a", 64))
	runTestUpdate(t, path, "")
	for _, sum := range []string{strings.Repeat("a", 64), "auto", strings.Repeat("b", 64)} {
		write(sum)
		err := runFrozenInstallDryRun(t, path, "")
		if (err != nil) != (sum == strings.Repeat("b", 64)) {
			t.Errorf("checksum %s: unexpected frozen result %v", sum, err)
		}
	}
}

func TestFrozenLiteralMirrors(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "schema.toml")
	src := `schema_version=1
[tools.demo]
candidate_order=[{kind="http",label="first"},{kind="http",label="second"}]
[tools.demo.first]
kind="http"
url="https://example.org/first"
checksum="sha256:` + strings.Repeat("a", 64) + `"
[tools.demo.second]
kind="http"
url="https://example.org/second"
checksum="sha256:` + strings.Repeat("b", 64) + `"
`
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	runTestUpdate(t, path, "")
	if err := runFrozenInstallDryRun(t, path, ""); err != nil {
		t.Fatal(err)
	}
}
