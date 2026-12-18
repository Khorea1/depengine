package integration

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Use the same CLI and declaration throughout. Changing only the pinned
// external source must change the result, even with npm available on PATH.
func TestCLIExternalLuaNPM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX npm fixture")
	}
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "TMPDIR"} {
		t.Setenv(key, root)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LC_ALL", "C")
	write := func(name, body string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(body), mode); err != nil { // #nosec G703 -- isolated test fixture
			t.Fatal(err)
		}
		return path
	}
	write("npm", `#!/bin/sh
echo "$@" >> "$HOME/calls"
case "$1" in
  ls) if test -f "$HOME/installed"; then
        echo '{"dependencies":{"demo":{"version":"1.2.3"}}}'
      else
        echo '{"name":"lib"}'
      fi ;;
  install) touch "$HOME/installed" ;;
  uninstall) rm "$HOME/installed" ;;
  *) exit 42 ;;
esac
`, 0700)
	schema := write("schema.toml", `schema_version=1
[tools.demo]
method_only=["npm"]
npm={pkg="demo",version="1.2.3"}
`, 0600)
	install := []string{"install", "--schema", schema, "--no-manifest", "--no-catalog"}
	source, err := os.ReadFile(filepath.Join(findModuleRoot(), "adapters", "npm.lua")) // #nosec G304 -- repository fixture
	if err != nil {
		t.Fatal(err)
	}
	pin := func(src []byte) {
		t.Setenv("DEPENGINE_LUA_ADAPTER_SHA256", fmt.Sprintf("sha256:%x", sha256.Sum256(src)))
	}
	path := write("adapter.lua", string(source), 0600)
	t.Setenv("DEPENGINE_LUA_ADAPTER", path)
	t.Setenv("DEPENGINE_LUA_ADAPTER_SHA256", "")
	if out, code := runDepengine(install...); code == 0 || !strings.Contains(out, "digest") {
		t.Fatalf("missing pin: %d %s", code, out)
	}
	pin(source)
	t.Setenv("DEPENGINE_LUA_ADAPTER", filepath.Join(root, "missing.lua"))
	if out, code := runDepengine(install...); code == 0 || !strings.Contains(out, "missing.lua") {
		t.Fatalf("missing file: %d %s", code, out)
	}
	t.Setenv("DEPENGINE_LUA_ADAPTER", path)
	override := `local req = ...
if req.phase == "resolve" then return {version="other"} end
` + string(source)
	write("adapter.lua", override, 0600)
	if out, code := runDepengine(install...); code == 0 || !strings.Contains(out, "SHA-256 mismatch") {
		t.Fatalf("changed source: %d %s", code, out)
	}
	pin([]byte(override))
	if out, code := runDepengine(install...); code == 0 || !strings.Contains(out, "Lua proposal changed") {
		t.Fatalf("external adapter bypassed: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
		t.Fatal("npm ran after failed resolution")
	}
	write("adapter.lua", string(source), 0600)
	pin(source)
	for _, cmd := range [][]string{install, install, {"remove", "demo", "--schema", schema}} {
		if out, code := runDepengine(cmd...); code != 0 {
			t.Fatalf("%v: %d %s", cmd, code, out)
		}
	}
	luaSchema := write("depends.lua", `return {schema_version=1, tools={
		{name="demo", strategies={{method="npm", pkg="demo", version="1.2.3"}}}
	}}`, 0600)
	out, code := runDepengine("install", "--schema", luaSchema, "--no-manifest", "--no-catalog")
	if code != 0 || strings.Contains(out, "git add schema.toml") || !strings.Contains(out, "depends.lua") {
		t.Fatalf("Lua project with external adapter: %d %s", code, out)
	}
	if out, code := runDepengine("remove", "demo", "--schema", luaSchema); code != 0 {
		t.Fatalf("Lua project removal: %d %s", code, out)
	}
	raw, err := os.ReadFile(filepath.Join(root, "calls")) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatal(err)
	}
	var mutations []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "ls -g --depth=0 --json" {
			mutations = append(mutations, line)
		}
	}
	const cycle = "install -g demo@1.2.3 --allow-scripts=demo\nuninstall -g demo"
	if strings.Join(mutations, "\n") != cycle+"\n"+cycle {
		t.Fatalf("unexpected npm trace: %s", raw)
	}
}
