package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/validate"
)

func luaManifest(t *testing.T, src string) *config.Schema {
	t.Helper()
	s, err := config.ParseManifestBytes("manifest.lua", []byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLuaEquivalentExplicitIntent(t *testing.T) {
	lua := luaManifest(t, `local function package(method,pkg)
 return {method=method,pkg=pkg}
end
return {name="fd",strategies={
 {method="native",pkg="fd",pkg_overrides={apt="fd-find",pkg="fd",emerge="sys-apps/fd",winget="sharkdp.fd"}},
 package("aur"),package("cargo","fd-find"),
 {method="cargo",label="other",pkg="fd-other",requires={"rust"},features={"x"},pre_install={run={"echo","hello"}}},
}}`)
	toml, err := config.ParseManifestBytes("manifest.toml", []byte(`schema_version=1
[packages.fd]
candidates = [
 {kind="native",config={pkg="fd",pkg_overrides={apt="fd-find",pkg="fd",emerge="sys-apps/fd",winget="sharkdp.fd"}}},
 {kind="aur",config={pkg="fd"}},
 {kind="cargo",config={pkg="fd-find"}},
 {kind="cargo",label="other",config={pkg="fd-other",requires=["rust"],features=["x"],pre_install={run=["echo","hello"]}}},
]
candidate_order=[{kind="native"},{kind="aur"},{kind="cargo"},{kind="cargo",label="other"}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := lua.Tools["fd"], toml.Tools["fd"]
	methods := config.SelectMethods(a, []string{"cargo"}, "apt")
	if len(methods) != 4 || !reflect.DeepEqual(methods, config.SelectMethods(b, nil, "")) {
		t.Fatalf("different candidates: %+v vs %+v", methods, b.Methods)
	}
	for i, m := range methods {
		p, err := planner.BuildCandidateIntent(a, m)
		if err != nil {
			t.Fatal(err)
		}
		q, err := planner.BuildCandidateIntent(b, b.Methods[i])
		if err != nil || !p.Candidate.Explicit || !reflect.DeepEqual(p, q) {
			t.Fatalf("intent %d differs: %v", i, err)
		}
	}
	lm, ls, err := lock.SnapshotIntentMetadata(lua)
	if err != nil {
		t.Fatal(err)
	}
	tm, ts, err := lock.SnapshotIntentMetadata(toml)
	if err != nil || !reflect.DeepEqual(lm, tm) || !reflect.DeepEqual(ls, ts) {
		t.Fatalf("intent hashes differ: %v", err)
	}
}

func TestLuaPackagesAndTypedFields(t *testing.T) {
	s := luaManifest(t, `local empty={}
 return { recipes={
 {name="black",strategies={{method="pipx"},{method="uv"}}},
 {name="golang",strategies={{method="native",pkg_overrides={apt="golang-go"}}}},
 {name="tldr",strategies={{method="cargo",pkg="tealdeer",requires=empty,arch_map=empty,features=empty,git="https://example.org/repo",secret_ref={provider="env",name="TOKEN"}},{method="brew",pkg="tealdeer"}}},
 {name="usql",strategies={{method="aur"},{method="yay",when={os={"linux"}}}}},
 }}`)
	for _, m := range s.Tools["black"].Methods {
		if m.Config["pkg"] != "black" {
			t.Fatal(m)
		}
	}
	if _, ok := s.Tools["golang"].Methods[0].Config["pkg"]; ok {
		t.Fatal("invented general package")
	}
	cargo := s.Tools["tldr"].Methods[0]
	if cargo.SecretRef == nil || cargo.SecretRef.Name != "TOKEN" || cargo.Config["secret_ref"] != nil || len(cargo.Requires) != 0 || len(cargo.ArchMap) != 0 || cargo.Config["pkg"] != "tealdeer" || !reflect.DeepEqual(cargo.Config["features"], []any{}) {
		t.Fatalf("typed fields: %+v", cargo)
	}
	methods := s.Tools["usql"].Methods
	if !slices.Equal(methods[0].When.DistroFamily, []string{"arch"}) || methods[1].Kind != "yay" || len(methods[1].When.DistroFamily) != 0 || !slices.Equal(methods[1].When.OS, []string{"linux"}) {
		t.Fatal("alias or condition changed")
	}
}

func TestLuaDistributionPresenceAndIntegrity(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	for _, checksum := range []string{digest, "sha256:auto"} {
		extra := ""
		if checksum == digest {
			extra = `,checksum="` + digest + `"`
		}
		s := luaManifest(t, `return {name="br",strategies={
    {method="github",repo="a/b",asset="br.zip",checksum="`+checksum+`",
     entrypoints={br="bin/br"},strip_components=2,distributions={
      {when={is_android=false},asset={regex="br[.]zip$"},strip_components=0,entrypoints={}`+extra+`},
      {when={is_android=true},strip_components=nil},
     }},
    {method="github",label="mirror",repo="c/d",asset="br.zip"},
  }}`)
		base := s.Tools["br"].Methods[0]
		m, err := config.SpecializeDistribution(base, &platform.Facts{})
		if err != nil || m == nil || m.Config["strip_components"] != int64(0) || len(m.Config["entrypoints"].(map[string]any)) != 0 || m.Config["checksum"] != checksum {
			t.Fatalf("zero/empty override: %+v %v", m, err)
		}
		other, err := config.SpecializeDistribution(base, &platform.Facts{IsAndroid: true})
		if err != nil || other == nil || other.Config["strip_components"] != int64(2) || other.Config["asset"] != "br.zip" {
			t.Fatalf("inheritance: %+v %v", other, err)
		}
	}
}

func TestLuaInvalidManifest(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`name="x"`, "strategies"},
		{`name="x",strategies={},extra=true`, "extra"},
		{`name="x",strategies={"cargo"}`, "strategies[1]"},
		{`name="x",strategies={{method="typo"}}`, "strategies[1].method"},
		{`name="x",strategies={{method="cargo",kind="apt"}}`, ".kind"},
		{`name="x",strategies={{method="cargo",config={}}}`, "strategies[1].config"},
		{`name="x",strategies={{method="cargo",label=""}}`, ".label"},
		{`name="x",strategies={{method="cargo",label="{os}"}}`, ".label"},
		{`name="x",strategies={{method="cargo"},{method="cargo"}}`, "duplicate"},
		{`name="x",strategies={{method="native",pkg_overrides={pacamn="x"}}}`, ".pacamn"},
		{`name="x",strategies={{method="native",pkg_overrides={}}}`, ".pkg_overrides"},
		{`name="x",strategies={{method="pipx",pkg=""}}`, ".pkg"},
		{`name="x",strategies={{method="npm",pkg=12}}`, ".pkg"},
		{`name="x",strategies={{method="aur",when={}}}`, "strategies[1].when"},
		{`name="x",strategies={{method="aur",secret_ref={provider="env",name="X"}}}`, ".secret_ref"},
		{`name="x",strategies={{method="http",repo="a/b",asset={regex="x$"}}}`, ".asset"},
		{`name="x",strategies={{method="github",repo="a/b",asset={regex="["}}}`, ".asset"},
		{`name="x",strategies={{method="github",repo="a/b",asset="x",distributions={{when={os={"linux"}},repo="c/d"}}}}`, ".distributions[1].repo"},
		{`name="x",strategies={{method="github",repo="a/b",asset="x",checksum="md5:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",distributions={{when={os={"linux"}},asset="y"}}}}`, ".distributions[1].checksum"},
		{`name="x",strategies={{method="github",repo="a/b",asset="x",checksum="md5:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",distributions={{when={os={"linux"}},asset="y",checksum="sha256:auto"}}}}`, ".distributions[1].checksum"},
	} {
		s, err := config.ParseManifestBytes("bad.lua", []byte("return {"+tc.body+"}"), nil)
		var parse *config.ParseSchemaError
		if s != nil || !errors.As(err, &parse) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", tc.body, err, tc.want)
		}
	}
	for _, kind := range []string{"go", "composer", "asdf", "flatpak"} {
		if _, err := config.ParseManifestBytes("bad.lua", []byte(`return {name="x",strategies={{method="`+kind+`"}}}`), nil); err == nil {
			t.Errorf("accepted missing pkg for %s", kind)
		}
	}
}

func TestLuaReplacesCatalogPolicy(t *testing.T) {
	for _, list := range []string{`{method="go",pkg="mvdan.cc/sh/v3/cmd/shfmt"}`, ""} {
		project, err := config.ParseProjectSchemaBytes("depends.lua", []byte(`return {schema_version=1,tools={"shfmt"}}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		manifest := luaManifest(t, `return {name="shfmt",strategies={`+list+`}}`)
		result, err := config.ResolveLayersWithOptional(project, manifest, config.NewCatalog([]string{"../../recipes"}), nil, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		tool := result.Schema.Tools["shfmt"]
		if (list == "") != tool.EmptyCandidateOrder() || len(tool.MethodOnly) != 0 || !reflect.DeepEqual(tool.Methods, manifest.Tools["shfmt"].Methods) {
			t.Fatalf("leaked catalog: %+v", tool)
		}
		if vr := validate.ValidateSchema(result.Schema, methodkind.KnownKinds()); vr.HasErrors() {
			t.Fatal(vr.Errors)
		}
		var policy, order bool
		for _, f := range result.Schema.Provenance["shfmt"] {
			if f.Source == config.LayerManifest {
				policy = policy || f.Field == "MethodOnly" && slices.Contains(f.Overridden, config.LayerCatalog)
				order = order || f.Field == "CandidateOrder"
			}
		}
		if !policy || !order {
			t.Fatalf("provenance=%+v", result.Schema.Provenance)
		}
	}
}

func TestLuaProjectAndCatalog(t *testing.T) {
	root := "../../docs/design/lua/exemplos"
	project, err := config.ParseProjectSchema(filepath.Join(root, "depends.lua"), nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := config.ParseManifest(filepath.Join(root, "manifest.lua"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.ResolveLayers(project, nil, nil, nil, false); err == nil || !strings.Contains(err.Error(), "unresolved requirement") {
		t.Fatalf("missing recipe: %v", err)
	}
	catalog := config.NewCatalog([]string{filepath.Join(root, "catalog")})
	result, err := config.ResolveLayers(project, manifest, catalog, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.CatalogCount != 1 || len(result.Schema.Tools["dev"].Methods) != 0 || len(result.Schema.Tools["dev"].EffectiveRequires(nil)) != 2 || len(result.Schema.Tools["fd"].Methods) != 3 {
		t.Fatal("example changed")
	}
	entries, err := catalog.List()
	if err != nil || len(entries) != 1 {
		t.Fatalf("list: %v %v", entries, err)
	}
	tmp := t.TempDir()
	file := filepath.Join(tmp, "x.lua")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`return {name="x",strategies={{method="cargo",pkg="x-{arch}"}}}`)
	catalog = config.NewCatalog([]string{tmp})
	r, err := catalog.Lookup("x")
	if err != nil {
		t.Fatal(err)
	}
	write(`return {name="x",strategies={}}`)
	r2, err := catalog.Lookup("x")
	if err != nil || r.Digest == r2.Digest {
		t.Fatal("digest unchanged", err)
	}
	s, err := r.Specialize(map[string]string{"arch": "arm64"})
	if err != nil || s.Tools["x"].Methods[0].Config["pkg"] != "x-arm64" {
		t.Fatalf("snapshot: %+v %v", s, err)
	}
	write(`return {name="other",strategies={}}`)
	if _, err := catalog.Lookup("x"); err == nil {
		t.Fatal("accepted different name")
	}
}

// Exercise the public spellings (including platform aliases) against actual
// method contracts. No network or adapter probe participates in this test.
func TestLuaRegisteredMethodParity(t *testing.T) {
	examples := map[string]string{
		"go":       `pkg="example.org/demo/cmd/demo"`,
		"composer": `pkg="vendor/demo"`, "flatpak": `pkg="org.example.Demo"`,
		"mas":       `pkg="123456"`,
		"container": `manager="docker",source="example.org/library/demo:1"`,
		"git":       `url="https://example.org/demo.git"`,
		"local":     `local_path="demo"`,
		"http":      `url="https://example.org/demo"`,
		"appimage":  `url="https://example.org/demo.AppImage"`,
		"android":   `url="https://example.org/demo.apk"`,
		"deb":       `url="https://example.org/demo.deb",pkg="demo"`,
		"github":    `repo="owner/demo",asset="demo.zip"`,
		"msi":       `url="https://example.org/demo.msi",product_name="Demo"`,
		"exe":       `url="https://example.org/demo.exe",product_name="Demo",publisher="Demo",install_args={"/S"},uninstall_exe="uninstall.exe"`,
		"msix":      `url="https://example.org/demo.msix",pkg="Demo",publisher="CN=Demo"`,
		"appx":      `url="https://example.org/demo.appx",pkg="Demo",publisher="CN=Demo"`,
		"macpkg":    `url="https://example.org/demo.pkg",package_id="org.example.demo"`,
		"dmg":       `url="https://example.org/demo.dmg",app="Demo.app"`,
	}
	for _, kind := range methodkind.KnownKinds() {
		t.Run(kind, func(t *testing.T) {
			cfg := examples[kind]
			if cfg == "" {
				cfg = `pkg="demo"`
			}
			lua := luaManifest(t, `return {name="demo",strategies={{method="`+kind+`",`+cfg+`}}}`)
			toml, err := config.ParseManifestBytes("manifest.toml", []byte(`schema_version=1
[packages.demo]
candidates=[{kind="`+kind+`",config={`+strings.NewReplacer("{", "[", "}", "]").Replace(cfg)+`}}]
candidate_order=[{kind="`+kind+`"}]
`), nil)
			if err != nil {
				t.Fatal(err)
			}
			actual := config.SelectMethods(lua.Tools["demo"], nil, "")
			expected := config.SelectMethods(toml.Tools["demo"], nil, "")
			if len(actual) != 1 || actual[0].Kind != kind || !reflect.DeepEqual(actual, expected) {
				t.Fatalf("different candidates: %+v vs %+v", actual, expected)
			}
			p, err := planner.BuildCandidateIntent(lua.Tools["demo"], actual[0])
			if err != nil {
				t.Fatal(err)
			}
			q, err := planner.BuildCandidateIntent(toml.Tools["demo"], expected[0])
			if err != nil || !reflect.DeepEqual(p, q) {
				t.Fatalf("intent mismatch: %v", err)
			}
		})
	}
}
