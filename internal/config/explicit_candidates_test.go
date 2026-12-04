package config

import "testing"

func TestExplicitCandidatesLayerReplacementAndClosedOrder(t *testing.T) {
	lower, err := ParseProjectSchemaBytes("lower.toml", []byte(`schema_version = 1
[tools.demo]
candidates = [{kind="go", label="z", config={pkg="old", version="v1.2.3", pre_install={run=["echo","hello"]}}}, {kind="go", label="a", config={pkg="other"}}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := ParseProjectSchemaBytes("upper.toml", []byte(`schema_version = 1
[tools.demo]
candidates = [{kind="go", label="z", config={pkg="new"}}]
candidate_order = [{kind="go", label="z"}, {kind="go", label="a"}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := MergeLayers(lower, upper).Tools["demo"]
	selected := SelectMethods(tool, []string{"native", "go"}, "native")
	if len(selected) != 2 || selected[0].Label != "z" || selected[1].Label != "a" || selected[0].Config["pkg"] != "new" {
		t.Fatalf("unexpected candidates: %+v", selected)
	}
	if _, ok := selected[0].Config["version"]; ok {
		t.Fatal("replaced candidate inherited version")
	}
	if len(selected[0].PreInstall) != 0 {
		t.Fatal("replaced candidate inherited hook")
	}
}

func TestExplicitCandidatesEmptyOrderAndInvalidIdentity(t *testing.T) {
	s, err := ParseProjectSchemaBytes("schema.toml", []byte(`schema_version = 1
[tools.demo]
candidates = [{kind="native", config={pkg="demo"}}]
candidate_order = []
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := SelectMethods(s.Tools["demo"], []string{"native"}, "native"); len(got) != 0 {
		t.Fatalf("empty order selected %v", got)
	}
	for _, body := range []string{
		`candidates = [{kind="go", config={pkg="x"}}, {kind="go", config={pkg="x"}}]`,
		`candidates = [{kind="{os}", config={pkg="x"}}]`,
		`candidates = [{kind="go", config={pkg="x"}}]
native = "x"`,
	} {
		if _, err := ParseProjectSchemaBytes("schema.toml", []byte("schema_version = 1\n[tools.demo]\n"+body+"\n"), map[string]string{"os": "go"}); err == nil {
			t.Fatalf("accepted invalid declaration %s", body)
		}
	}
}

func TestExplicitCandidatesAllLayersAndProvenance(t *testing.T) {
	recipe, err := ParseRecipeBytes("demo.toml", []byte(`recipe_version=1
[packages.demo]
candidates=[{kind="native", config={pkg="recipe"}}]
candidate_order=[{kind="native"}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := parseDocumentBytes("manifest.toml", []byte(`schema_version=1
[packages.demo]
candidates=[{kind="native", config={pkg="manifest"}}]
`), nil, "packages", "schema_version", false)
	if err != nil {
		t.Fatal(err)
	}
	project, err := ParseProjectSchemaBytes("project.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="native", config={pkg="project"}}]
candidate_order=[]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	resolved := MergeLayersWithProvenance(recipe, manifest, project)
	tool := resolved.Tools["demo"]
	if len(tool.Methods) != 1 || tool.Methods[0].Config["pkg"] != "project" {
		t.Fatalf("wrong effective candidate: %+v", tool.Methods)
	}
	if len(SelectMethods(tool, []string{"native"}, "native")) != 0 {
		t.Fatal("empty upper order did not close candidate list")
	}
	found := false
	for _, field := range resolved.Provenance["demo"] {
		if field.Field == "CandidateOrder" && field.Source == LayerSchema {
			found = true
		}
	}
	if !found {
		t.Fatal("missing project candidate-order provenance")
	}
}

func TestExplicitCandidateLegacyUpperStillMerges(t *testing.T) {
	lower, err := ParseProjectSchemaBytes("lower.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="cargo", label="z", config={pkg="old", version="v1.2.3", pre_install={run=["echo","hello"]}}}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := ParseProjectSchemaBytes("upper.toml", []byte(`schema_version=1
[tools.demo]
z={kind="cargo", pkg="new"}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	candidate := MergeLayers(lower, upper).Tools["demo"].Methods[0]
	if candidate.Config["pkg"] != "new" || candidate.Config["version"] != "v1.2.3" || len(candidate.PreInstall) != 1 {
		t.Fatalf("legacy upper did not merge: %+v", candidate)
	}
}

func TestExplicitCandidateAbsentOrderFailsClosed(t *testing.T) {
	schema, err := ParseProjectSchemaBytes("project.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="native", config={pkg="demo"}}]
candidate_order=[{kind="native"}, {kind="cargo"}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := schema.Tools["demo"]
	if tool.CandidateOrderError() == nil || len(SelectMethods(tool, nil, "native")) != 0 {
		t.Fatal("unresolved identity allowed a partial candidate sequence")
	}
}

func TestExplicitCandidateReplacementDropsCredentialsAndConditions(t *testing.T) {
	lower, err := ParseProjectSchemaBytes("lower.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="http", config={url="https://example.test/old", checksum="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", secret_ref={provider="env", name="TOKEN"}, when={os=["linux"]}}}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := ParseProjectSchemaBytes("upper.toml", []byte(`schema_version=1
[tools.demo]
candidates=[{kind="http", config={url="https://example.test/new", checksum="sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	candidate := MergeLayers(lower, upper).Tools["demo"].Methods[0]
	if candidate.SecretRef != nil || candidate.When != nil || candidate.Config["url"] != "https://example.test/new" {
		t.Fatalf("replacement retained inherited fields: %+v", candidate)
	}
}
