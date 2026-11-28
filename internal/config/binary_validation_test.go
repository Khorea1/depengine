package config

import (
	"strconv"
	"strings"
	"testing"
)

func TestParseEntrypointNamesMustBeBasenames(t *testing.T) {
	for _, name := range []string{"../outside", "bin/tool", `dir\tool`, `C:\outside`, `.`, `..`} {
		t.Run(name, func(t *testing.T) {
			schema := "schema_version = 1\n[tools]\ntool = { github = { repo = \"o/tool\", asset = \"tool.tar.gz\", entrypoints = { " + strconv.Quote(name) + " = \"bin/tool\" } } }\n"
			path := writeTempSchema(t, schema)
			_, err := ParseProjectSchema(path, nil)
			if err == nil || !strings.Contains(err.Error(), "single filename") {
				t.Fatalf("ParseProjectSchema accepted unsafe entrypoint name %q: %v", name, err)
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		schema := "schema_version = 1\n[tools]\ntool = { github = { repo = \"o/tool\", asset = \"tool.tar.gz\", entrypoints = { \"\" = \"bin/tool\" } } }\n"
		path := writeTempSchema(t, schema)
		_, err := ParseProjectSchema(path, nil)
		if err == nil || !strings.Contains(err.Error(), "entrypoint name is required") {
			t.Fatalf("ParseProjectSchema accepted an empty entrypoint name: %v", err)
		}
	})
}

func TestParseDistributionEntrypointNamesMustBeBasenames(t *testing.T) {
	schema := "schema_version = 1\n" +
		"[tools.tool.github]\n" +
		"repo = \"o/tool\"\n" +
		"asset = \"tool.tar.gz\"\n" +
		"[[tools.tool.github.distributions]]\n" +
		"when = { os = [\"linux\"] }\n" +
		"entrypoints = { \"../outside\" = \"bin/tool\" }\n"
	path := writeTempSchema(t, schema)
	_, err := ParseProjectSchema(path, nil)
	if err == nil || !strings.Contains(err.Error(), "single filename") {
		t.Fatalf("ParseProjectSchema accepted an escaping distribution entrypoint: %v", err)
	}
}

func TestParseHTTPBinaryMustBeBasename(t *testing.T) {
	for _, name := range []string{"/tmp/escape", "../outside", "bin/tool", `C:\outside`, `dir\tool`} {
		t.Run(name, func(t *testing.T) {
			path := writeTempSchema(t, "schema_version = 1\n[tools]\ntool = { http = { url = \"https://example.com/tool\", binary = "+strconv.Quote(name)+" } }\n")
			_, err := ParseProjectSchema(path, nil)
			if err == nil || !strings.Contains(err.Error(), "binary") {
				t.Fatalf("ParseProjectSchema accepted unsafe binary %q: %v", name, err)
			}
		})
	}
}
