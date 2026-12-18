package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
)

// A nonmatching distribution must never contact GitHub. The HTTP alternative
// has an immutable checksum and can be projected and dry-run offline.
func TestLuaUpdateFrozenRoundTrip(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "depends.lua")
	const github = `{method="github",repo="owner/project",asset="demo.zip",
 distributions={{when={os={"not-this-os"}}}}}`
	http := `{method="http",url="https://example.org/demo",checksum="sha256:` + strings.Repeat("b", 64) + `"}`
	write := func(strategies string) {
		t.Helper()
		// A group with a mandatory dependency must fail when that dependency
		// cannot be installed. Only add the group for the applicable variant.
		group := ""
		if strings.Contains(strategies, http) {
			group = `{name="dev",group=true,requires={"demo"}},`
		}
		src := `return {schema_version=1,tools={
   {name="demo",strategies={` + strategies + `}},
   ` + group + `
  }}`
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, fallback := range []bool{false, true} {
		strategies := github
		if fallback {
			strategies += "," + http
		}
		write(strategies)
		runTestUpdate(t, path, "")
		lk, err := lock.Load(lock.DefaultPath(path))
		if err != nil || lk == nil {
			t.Fatalf("missing lock: %v", err)
		}
		doc, err := lk.ProjectionDocument()
		if err != nil {
			t.Fatal(err)
		}
		if fallback {
			if len(doc.Entries) != 1 || doc.Entries[0].Candidate.Method != "http" {
				t.Fatalf("wrong fallback: %+v", doc)
			}
		} else if len(doc.Entries) != 0 {
			t.Fatalf("unexpected coverage: %+v", doc)
		}
		if err := runFrozenInstallDryRun(t, path, ""); err != nil {
			t.Fatalf("frozen, fallback=%v: %v", fallback, err)
		}
		if !fallback {
			write(github + "," + http)
			if err := runFrozenInstallDryRun(t, path, ""); err == nil {
				t.Fatal("accepted a missing fallback pin")
			}
		}
	}
	write("")
	if err := runTestUpdateResult(t, path, ""); err == nil {
		t.Fatal("updated an explicitly empty selection")
	}
	if err := runFrozenInstallDryRun(t, path, ""); err == nil {
		t.Fatal("accepted an explicitly empty selection")
	}
}

func TestLuaEmptyOrderAndVirtualGroup(t *testing.T) {
	s, err := config.ParseProjectSchemaBytes("depends.lua", []byte(`return {schema_version=1,tools={
 {name="blocked",strategies={}}, {name="group",group=true,requires={"blocked"}},
 }}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	ex := exec.New()
	exec.WithDryRun()(ex)
	ctx := t.Context()
	attempts := ex.ExplainTool(ctx, s.Tools["blocked"], "")
	if len(attempts) != 1 || attempts[0].ReasonCode != "empty_candidate_order" || attempts[0].Status != "failed" {
		t.Fatalf("unexpected explanation: %+v", attempts)
	}
	attempts = ex.ExplainTool(ctx, s.Tools["group"], "")
	if len(attempts) != 1 || attempts[0].ReasonCode != exec.ReasonVirtual {
		t.Fatal(attempts)
	}
	if _, err := ex.Execute(ctx, s, ""); err == nil || !strings.Contains(err.Error(), "candidate_order") {
		t.Fatalf("empty execute: %v", err)
	}
}
