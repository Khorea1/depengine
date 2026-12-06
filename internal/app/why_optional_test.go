package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestWhyOptionalDependencies(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "schema.toml")
	schema := `schema_version = 1
[tools.app]
requires = ["required"]
optional_requires = ["required", "bat", "fzf"]
[tools.required]
[tools.bat]
[tools.fzf]
`
	if err := os.WriteFile(path, []byte(schema), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                 string
		selection            config.OptionalSelection
		selected, unselected []string
	}{
		{"none", config.OptionalSelection{Mode: config.OptionalNone}, []string{}, []string{"bat", "fzf"}},
		{"named", config.OptionalSelection{Mode: config.OptionalSelected, Names: []string{"bat"}}, []string{"bat"}, []string{"fzf"}},
		{"all", config.OptionalSelection{Mode: config.OptionalAll}, []string{"bat", "fzf"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), optionalSelectionKey{}, &tc.selection)
			manifest, noManifest, fields := "", true, false
			jsonOut := true
			out := captureStdout(t, func() {
				if err := runWhy(ctx, "app", whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			var report whyReport
			if err := json.Unmarshal(decodeEnvelope(t, out).Data, &report); err != nil {
				t.Fatal(err)
			}
			want := &whyDependencies{Required: []string{"required"}, OptionalSelected: tc.selected, OptionalUnselected: tc.unselected}
			if !reflect.DeepEqual(report.Dependencies, want) {
				t.Fatalf("dependencies = %+v, want %+v", report.Dependencies, want)
			}
			jsonOut = false
			out = captureStdout(t, func() {
				if err := runWhy(ctx, "app", whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			if !strings.Contains(out, "Required: required") {
				t.Fatalf("missing required: %s", out)
			}
			if len(tc.selected) > 0 && !strings.Contains(out, "Optional selected: "+strings.Join(tc.selected, ", ")) {
				t.Fatalf("missing selected: %s", out)
			}
			if len(tc.unselected) > 0 && !strings.Contains(out, "Optional not selected: "+strings.Join(tc.unselected, ", ")) {
				t.Fatalf("missing unselected: %s", out)
			}
			jsonOut = true
			out = captureStdout(t, func() {
				if err := runWhyAll(ctx, whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			var reports []whyReport
			if err := json.Unmarshal(decodeEnvelope(t, out).Data, &reports); err != nil {
				t.Fatal(err)
			}
			for _, r := range reports {
				if r.Tool == "app" && !reflect.DeepEqual(r.Dependencies, want) {
					t.Fatalf("why --all dependencies = %+v, want %+v", r.Dependencies, want)
				}
				if r.Tool != "app" && r.Dependencies != nil {
					t.Fatalf("unexpected dependencies for %s: %+v", r.Tool, r.Dependencies)
				}
			}
			jsonOut = false
			out = captureStdout(t, func() {
				if err := runWhyAll(ctx, whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			if !strings.Contains(out, "Required: required") {
				t.Fatalf("why --all missing dependencies: %s", out)
			}
		})
	}
}
