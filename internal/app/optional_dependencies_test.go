package app

import (
	"bytes"
	"context"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/spf13/cobra"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/graph"
)

func TestOptionalDependenciesSelectorAndLockCoverage(t *testing.T) {
	for _, tc := range []struct {
		selection string
		want      []string
	}{
		{`[]`, []string{"app"}},
		{`["extra"]`, []string{"app", "extra", "leaf"}},
	} {
		s, err := config.ParseProjectSchemaBytes("schema.toml", []byte(`schema_version = 1
[defaults]
optional_dependencies = `+tc.selection+`
[tools.app]
optional_requires = ["extra"]
tags = ["cli"]
native = true
[tools.extra]
dependency_only = true
requires = ["leaf"]
native = true
[tools.leaf]
dependency_only = true
native = true
`), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, filter := range []map[string]*config.Tool{
			filterTools(s.Tools, "", "", "cli"),
			filterTools(s.Tools, "app", "extra", ""),
			filterTools(s.Tools, "", "", ""),
		} {
			if got := universalLockCoverageNames(filter); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s: lock coverage %v, want %v", tc.selection, got, tc.want)
			}
		}
		g := graph.BuildDeclaredGraph(s.Tools)
		active := false
		for _, edge := range g.Edges {
			active = active || (edge.From == "extra" && edge.To == "app")
		}
		if active != (len(tc.want) > 1) {
			t.Fatalf("%s: graph edge present = %v", tc.selection, active)
		}
	}
}

func TestOptionalCLISelectionAndSeparateLocks(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	schema := writeUpdateTestSchema(t, root, `schema_version = 1
[defaults]
optional_dependencies = []
[tools.app]
optional_requires = ["extra", "other"]
http = { url = "https://example.org/demo", checksum = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }
[tools.extra]
dependency_only = true
http = { url = "https://example.org/demo", checksum = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }
[tools.other]
dependency_only = true
http = { url = "https://example.org/demo", checksum = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }
`)
	manifest := filepath.Join(root, "manifest.toml")
	if err := os.WriteFile(manifest, []byte("schema_version = 1\n[defaults]\noptional_dependencies = [\"extra\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	execCmd := func(cmd *cobra.Command, args ...string) error {
		t.Helper()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(append([]string{"--schema", schema, "--manifest", manifest, "--no-catalog"}, args...))
		return cmd.ExecuteContext(context.Background())
	}
	for _, tc := range []struct {
		flag   string
		extras []string
		fail   bool
	}{
		{"", []string{"extra"}, false},
		{"--with-optional", []string{"extra", "other"}, false},
		{"--with-optional=other", []string{"other"}, false},
		{"--without-optional", nil, false},
		{"--with-optional=typo", nil, true},
		{"--with-optional=*,other", nil, true},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			args := []string{"--only", "app", "--format", "mermaid"}
			if tc.flag != "" {
				args = append(args, tc.flag)
			}
			var err error
			out := captureStdout(t, func() { err = execCmd(newGraphCmd(), args...) })
			if tc.fail {
				if err == nil {
					t.Fatal("expected selector error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, extra := range []string{"extra", "other"} {
				selection := "optional not selected"
				for _, name := range tc.extras {
					if extra == name {
						selection = "optional selected"
					}
				}
				if !strings.Contains(out, extra+" -.->|"+selection+"| app") {
					t.Fatalf("%s (%s): %s", extra, selection, out)
				}
			}
		})
	}
	if err := execCmd(newValidateCmd(), "--with-optional", "--without-optional"); err == nil {
		t.Fatal("conflicting flags accepted")
	}
	desktop, server := filepath.Join(root, "desktop.lock"), filepath.Join(root, "server.lock")
	if err := execCmd(newUpdateCmd(), "--with-optional", "--lock", desktop, "--quiet"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(desktop) // #nosec G304 -- path is inside the test's temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if err := execCmd(newUpdateCmd(), "--without-optional", "--lock", server, "--quiet"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(desktop) // #nosec G304 -- path is inside the test's temporary directory.
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("server update changed desktop lock")
	}
	for _, variant := range []struct {
		path, flag string
		want       []string
	}{
		{desktop, "--with-optional", []string{"app", "extra", "other"}},
		{server, "--without-optional", []string{"app"}},
	} {
		lk, err := lock.Load(variant.path)
		if err != nil || lk == nil {
			t.Fatalf("load: %v", err)
		}
		doc, err := lk.ProjectionDocument()
		if err != nil {
			t.Fatal(err)
		}
		if err := doc.VerifyCoverage(variant.want); err != nil {
			t.Fatal(err)
		}
		if len(doc.Entries) != len(variant.want) {
			t.Fatalf("unexpected coverage: %v", doc.Entries)
		}
		if err := execCmd(newInstallCmd(), variant.flag, "--lock", variant.path, "--dry-run", "--frozen-lockfile", "--quiet"); err != nil {
			t.Fatal(err)
		}
	}
}
