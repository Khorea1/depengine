package planner_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
)

// Models an export that keeps fzf's methods and order but replaces the
// inferred native fallback with an explicit record, without loading a catalog.
func TestFzfInferredNativeLockIdentityBaseline(t *testing.T) {
	intents := func(body string) []plan.ResolvedInstallPlan {
		t.Helper()
		schema, err := config.ParseProjectSchemaBytes("fzf.toml", []byte("schema_version = 1\n"+body), nil)
		if err != nil {
			t.Fatal(err)
		}
		tool := schema.Tools["fzf"]
		methods := config.SelectMethods(tool, []string{"native", "go"}, "native")
		if len(methods) != 2 || methods[0].Kind != "native" || methods[1].Kind != "go" {
			t.Fatalf("selection = %+v, want native then go", methods)
		}
		var out []plan.ResolvedInstallPlan
		for _, method := range methods {
			intent, err := planner.BuildCandidateIntent(tool, method)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, intent)
		}
		return out
	}

	legacy := intents(`[tools]
fzf = { go = "github.com/junegunn/fzf" }
`)
	explicit := intents(`[tools.fzf]
candidates = [
  { kind = "native", config = { pkg = "fzf" } },
  { kind = "go", config = { pkg = "github.com/junegunn/fzf" } },
]
candidate_order = [{ kind = "native" }, { kind = "go" }]
`)
	if legacy[0].Candidate.Explicit || !explicit[0].Candidate.Explicit {
		t.Fatalf("native identities = %+v, %+v; expected inferred then explicit", legacy[0].Candidate, explicit[0].Candidate)
	}
	native := legacy[0].Candidate
	native.Explicit = true
	if native != explicit[0].Candidate || legacy[0].Identity.Package != "fzf" || explicit[0].Identity.Package != "fzf" {
		t.Fatal("native candidate identity must differ only in explicitness, with the same package")
	}
	if legacy[1].Candidate != explicit[1].Candidate || legacy[1].Identity.Package != explicit[1].Identity.Package {
		t.Fatal("the Go alternative must preserve identity and package")
	}

	legacy[0].LockDelegated, explicit[0].LockDelegated = true, true
	doc, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{legacy[0]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.EntryForPlan(legacy[0]); err != nil {
		t.Fatalf("lock rejected the original intent: %v", err)
	}
	if _, err := doc.EntryForPlan(explicit[0]); !errors.Is(err, plan.ErrLockMismatch) || !strings.Contains(err.Error(), "selected candidate changed") {
		t.Fatalf("lock comparison = %v, want selected candidate changed", err)
	}
}
