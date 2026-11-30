package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestCatalogListCLIJSONAndText(t *testing.T) {
	setEnglishLocale(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "alpha.toml"), []byte("recipe_version = 1\n[packages.alpha]\ndescription = \"Alpha description\"\n[packages.alpha.native]\npkg = \"alpha\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"json", "text"} {
		t.Run(format, func(t *testing.T) {
			cmd := newRootCmd()
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			args := []string{"catalog", "list", "--catalog", root}
			if format == "json" {
				args = append(args, "--json")
			}
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if stderr.Len() != 0 {
				t.Fatalf("unexpected stderr: %q", stderr.String())
			}
			if format == "json" {
				var payload struct {
					Version int                     `json:"version"`
					Command string                  `json:"command"`
					Data    []config.CatalogListing `json:"data"`
				}
				if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Version != 1 || payload.Command != "catalog-list" || len(payload.Data) != 2 ||
					payload.Data[0].Name != "alpha" || payload.Data[0].RootIndex != 0 || payload.Data[0].Description != "Alpha description" || payload.Data[1].Name != "golang" {
					t.Fatalf("unexpected JSON payload: %+v", payload)
				}
			} else if !strings.Contains(stdout.String(), "NAME") || !strings.Contains(stdout.String(), "alpha") || !strings.Contains(stdout.String(), "golang") || !strings.Contains(stdout.String(), "Alpha description") {
				t.Fatalf("unexpected text output: %q", stdout.String())
			}
		})
	}
}

func TestCatalogListCLIDisabledAndErrors(t *testing.T) {
	setEnglishLocale(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "bad.toml"), []byte("not valid = ["), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"disabled", []string{"catalog", "list", "--no-catalog", "--json"}, 0, `"data": []`},
		{"invalid recipe", []string{"catalog", "list", "--catalog", root, "--json"}, 2, `"error":`},
		{"conflicting flags", []string{"catalog", "list", "--catalog", root, "--no-catalog", "--json"}, 2, `"error":`},
		{"invalid format", []string{"catalog", "list", "--format", "xml"}, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newRootCmd()
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if tc.code == 0 && err != nil {
				t.Fatal(err)
			}
			if tc.code != 0 {
				var exitErr *ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != tc.code {
					t.Fatalf("Execute() = %v, want exit %d", err, tc.code)
				}
				if stderr.Len() == 0 {
					t.Fatal("error must include a diagnostic in stderr")
				}
			}
			if !strings.Contains(stdout.String(), tc.want) {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tc.want)
			}
		})
	}
}
