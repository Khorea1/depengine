package exec

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/state"
)

func TestOptionalDependenciesExecution(t *testing.T) {
	for _, tc := range []struct {
		name      string
		selection string
		failExtra bool
		want      []string
		failed    int
	}{
		{"disabled", `[]`, false, []string{"owner"}, 0},
		{"selected", `["extra"]`, false, []string{"extra", "owner"}, 0},
		{"selected failure blocks owner", `["extra"]`, true, []string{"extra"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			s, err := config.ParseProjectSchemaBytes("schema.toml", []byte(`schema_version = 1
[defaults]
optional_dependencies = `+tc.selection+`
[tools.owner]
optional_requires = ["extra"]
method_only = ["go"]
go = "example.test/owner"
[tools.extra]
dependency_only = true
method_only = ["go"]
go = "example.test/extra"
`), nil)
			if err != nil {
				t.Fatal(err)
			}
			var installed []string
			adapter := &testMockAdapter{kindValue: "go", stateful: true, installFunc: func(name string) error {
				installed = append(installed, name)
				if name == "extra" && tc.failExtra {
					return errors.New("extra failed")
				}
				return nil
			}}
			ex := New()
			WithAdapters(adapter)(ex)
			WithSchemaInfo("/test/schema.toml", time.Now())(ex)
			report, err := ex.Execute(context.Background(), s, "")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(installed, tc.want) || report.Failed != tc.failed {
				t.Fatalf("attempts %v, failures %d, report %+v", installed, report.Failed, report.Tools)
			}
			if tc.name == "selected" {
				st, err := state.LoadFrom(state.DefaultPath())
				if err != nil {
					t.Fatal(err)
				}
				resource, err := plan.PrerequisiteResource("extra")
				if err != nil {
					t.Fatal(err)
				}
				if st.Tools["extra"].RootRequested || len(st.OwnedResources) != 1 || st.OwnedResources[0].Resource != resource || !reflect.DeepEqual(st.OwnedResources[0].Dependents, []string{"owner"}) {
					t.Fatalf("unexpected prerequisite ownership: %+v", st.OwnedResources)
				}
			}
		})
	}
}
