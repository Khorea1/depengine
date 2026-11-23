#!/usr/bin/env python3
"""Comparative lifecycle probe: depengine vs metapac on one disposable host.

The product-viability review (docs/research/2026-11-22-product-viability-review.md)
requires real comparative evidence, not README-level claims. This probe runs
four scenarios in isolated containers with two real managers (npm and pipx):

1. metapac declares one logical tool under both backends.
2. metapac removes a package it never installed after it leaves the group file.
3. depengine finds the same pre-existing package and refuses to own/remove it.
4. depengine refuses to create a second manager installation after a preference
   change.

Every scenario is self-contained (`docker run --rm`) and prints machine-readable
observations to observed.json. It mutates only the container.

Usage:
    python3 probe.py            # run all scenarios
    python3 probe.py 3          # run one scenario by id
"""

from __future__ import annotations

import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[2]
IMAGE = "depengine-probe-033"

SCENARIOS: dict[int, tuple[str, str, str]] = {
    1: (
        "metapac_two_backends_one_tool",
        "One logical tool declared for npm and pipx.",
        r"""
set -u
export HOME=/root
CFG="$HOME/.config/metapac"
mkdir -p "$CFG/groups"
printf 'enabled_backends = ["npm", "pipx"]\n' > "$CFG/config.toml"
printf 'npm = { packages = ["cowsay"] }\n' > "$CFG/groups/npm.toml"
printf 'pipx = { packages = ["cowsay"] }\n' > "$CFG/groups/pipx.toml"

echo '=== sync (both backends declare cowsay)'
metapac sync --no-confirm; echo "SYNC_EXIT=$?"
echo '=== npm global packages'; npm ls -g --depth=0
echo '=== pipx list'; pipx list --short 2>/dev/null || pipx list
echo '=== resolved commands'; type -a cowsay
echo '=== npm copy path'; readlink -f "$(npm root -g)/cowsay" 2>/dev/null
echo '=== running copy'; cowsay --version 2>&1 | head -2

echo '=== drop npm declaration, keep pipx'
printf 'npm = { packages = [] }\n' > "$CFG/groups/npm.toml"
metapac clean --no-confirm; echo "CLEAN_EXIT=$?"
echo '=== npm global packages after clean'; npm ls -g --depth=0
echo '=== pipx list after clean'; pipx list --short 2>/dev/null || pipx list
echo '=== resolved commands after clean'; type -a cowsay
echo '=== pipx copy after clean'; ls -l "$HOME/.local/bin/cowsay" 2>&1
echo '=== pipx copy runs'; "$HOME/.local/bin/cowsay" --version 2>&1 | head -1
""",
    ),
    2: (
        "metapac_removes_preexisting_package",
        "A package installed outside metapac is cleaned up after leaving the group file.",
        r"""
set -u
export HOME=/root
echo '=== install cowsay outside metapac'
npm install -g cowsay >/dev/null 2>&1; echo "OUTSIDE_INSTALL_EXIT=$?"
npm ls -g --depth=0
echo '=== metapac sees it as unmanaged'
CFG="$HOME/.config/metapac"
mkdir -p "$CFG/groups"
printf 'enabled_backends = ["npm"]\n' > "$CFG/config.toml"
printf 'npm = { packages = [] }\n' > "$CFG/groups/all.toml"
metapac unmanaged; echo "UNMANAGED_EXIT=$?"
echo '=== clean with empty group file'
metapac clean --no-confirm; echo "CLEAN_EXIT=$?"
echo '=== npm global packages after clean'; npm ls -g --depth=0
echo '=== command after clean'; command -v cowsay || echo 'cowsay absent'
""",
    ),
    3: (
        "depengine_refuses_preexisting_ownership",
        "depengine observes an external installation and refuses to own or remove it.",
        r"""
set -u
export HOME=/root
echo '=== install cowsay outside depengine'
npm install -g cowsay >/dev/null 2>&1; echo "OUTSIDE_INSTALL_EXIT=$?"
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.cowsay]
[tools.cowsay.npm]
EOF
echo '=== depengine install over the external installation'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "INSTALL_EXIT=$?"
echo '=== depengine status'
depengine status --schema schema.toml; echo "STATUS_EXIT=$?"
echo '=== depengine remove the observed tool'
depengine remove cowsay; echo "REMOVE_EXIT=$?"
echo '=== host after depengine remove'; npm ls -g --depth=0; command -v cowsay || echo 'cowsay absent'
""",
    ),
    6: (
        "depengine_cross_kind_same_package_name",
        "Two logical tools using different managers can still install the same package name.",
        r"""
set -u
export HOME=/root
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1

[tools.npm-cowsay]
[tools.npm-cowsay.npm]
pkg = "cowsay"

[tools.pipx-cowsay]
[tools.pipx-cowsay.pipx]
pkg = "cowsay"
EOF

echo '=== install two logical tools whose managers resolve the same package name'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "INSTALL_EXIT=$?"
echo '=== npm and pipx copies coexist?'; npm ls -g --depth=0; pipx list --short 2>/dev/null || pipx list
echo '=== status'; depengine status --schema schema.toml

echo '=== remove the npm tool only'
depengine remove npm-cowsay --schema schema.toml; echo "REMOVE_EXIT=$?"
echo '=== npm after remove'; npm ls -g --depth=0
echo '=== pipx after remove'; pipx list --short 2>/dev/null || pipx list
""",
    ),
    7: (
        "interrupted_postinstall_adoption",
        "A killed npm postinstall is retried silently by metapac and blocked by depengine.",
        r"""
set -u
export HOME=/root
mkdir -p /fixture && cd /fixture
cat > package.json <<'EOF'
{"name":"depengine-partial-033","version":"1.0.0","bin":{"depengine-partial-033":"index.js"},"scripts":{"postinstall":"node postinstall.js"}}
EOF
cat > index.js <<'EOF'
console.log('fixture');
EOF
cat > postinstall.js <<'EOF'
const fs = require('fs');
fs.writeFileSync('/tmp/depengine-side-effect', 'postinstall ran\n');
setTimeout(() => process.exit(0), 60000);
EOF
npm pack --pack-destination /tmp >/dev/null 2>&1; echo "PACK_EXIT=$?"
node -e "const fs=require('fs');const p=require('/fixture/package.json');p.dist={tarball:'http://127.0.0.1:4873/depengine-partial-033/-/depengine-partial-033-1.0.0.tgz'};fs.writeFileSync('/tmp/packument.json',JSON.stringify({name:p.name,'dist-tags':{latest:p.version},versions:{[p.version]:p}}))"
cat > /tmp/registry.js <<'EOF'
const http = require('http'), fs = require('fs');
const pack = fs.readFileSync('/tmp/packument.json');
const tgz = '/tmp/depengine-partial-033-1.0.0.tgz';
http.createServer((req, res) => {
  if (req.url === '/depengine-partial-033') { res.writeHead(200, {'content-type': 'application/json'}); res.end(pack); return; }
  if (req.url.startsWith('/depengine-partial-033/-/')) { res.writeHead(200, {'content-type': 'application/octet-stream'}); fs.createReadStream(tgz).pipe(res); return; }
  res.writeHead(404); res.end();
}).listen(4873, '127.0.0.1');
EOF
node /tmp/registry.js & REGISTRY=$!
export NPM_CONFIG_REGISTRY=http://127.0.0.1:4873/

wait_for_marker() {
  for _ in $(seq 1 120); do [ -f /tmp/depengine-side-effect ] && return 0; sleep 0.5; done
  return 1
}
kill_installer() {
  pkill -9 -f 'postinstall.js' 2>/dev/null || true
  pkill -9 -f 'npm-cli.js' 2>/dev/null || true
  pkill -9 -f 'npm exec' 2>/dev/null || true
}

mkdir -p "$HOME/.config/metapac/groups"
printf 'enabled_backends = ["npm"]\n' > "$HOME/.config/metapac/config.toml"
printf 'npm = { packages = ["depengine-partial-033"] }\n' > "$HOME/.config/metapac/groups/fixture.toml"

echo '=== metapac sync interrupted during postinstall'
metapac sync --no-confirm & META=$!
if wait_for_marker; then echo 'MARKER_OBSERVED=yes'; else echo 'MARKER_OBSERVED=no'; fi
kill_installer
wait $META 2>/dev/null; echo "METAPAC_INTERRUPTED_EXIT=$?"
echo '=== npm inventory after interruption'; npm ls -g --depth=0
echo '=== rerun metapac sync'
metapac sync --no-confirm; echo "METAPAC_RERUN_EXIT=$?"
echo '=== npm inventory after rerun'; npm ls -g --depth=0
echo '=== depengine sees the interrupted package'
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.partial]
[tools.partial.npm]
pkg = "depengine-partial-033"
EOF
depengine install --schema schema.toml --no-manifest --no-catalog; echo "DEPENGINE_OVER_INTERRUPTED_EXIT=$?"
depengine status --schema schema.toml; echo "DEPENGINE_STATUS_EXIT=$?"

# Clean up the metapac copy and the observation record, then use a fresh
# state root so depengine actually reaches npm instead of refusing an
# externally observed record.
npm uninstall -g depengine-partial-033 >/dev/null 2>&1 || true
rm -f /tmp/depengine-side-effect
export XDG_STATE_HOME=/root/dep-state-7

echo '=== depengine install interrupted during postinstall'
depengine install --schema schema.toml --no-manifest --no-catalog & DEP=$!
if wait_for_marker; then echo 'DEPENGINE_MARKER_OBSERVED=yes'; else echo 'DEPENGINE_MARKER_OBSERVED=no'; fi
if npm ls -g --depth=0 2>/dev/null | grep -q depengine-partial-033; then echo 'NPM_VISIBLE_AT_KILL=yes'; else echo 'NPM_VISIBLE_AT_KILL=no'; fi
kill_installer
wait $DEP 2>/dev/null; echo "DEPENGINE_INTERRUPTED_EXIT=$?"
echo '=== npm inventory after depengine interruption'; npm ls -g --depth=0
echo '=== rerun depengine install'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "DEPENGINE_RERUN_EXIT=$?"
depengine status --schema schema.toml; echo "DEPENGINE_STATUS2_EXIT=$?"
echo '=== inventory after depengine rerun'; npm ls -g --depth=0

kill $REGISTRY 2>/dev/null || true
""",
    ),
    5: (
        "portable_schema_per_host_method",
        "One unchanged schema selects the available manager; metapac needs per-backend declarations.",
        r"""
set -u
export HOME=/root
PIPX_BIN=$(command -v pipx)

cat > /tmp/schema.toml <<'EOF'
schema_version = 1
[tools.cowsay]
method_prefer = ["pipx", "npm"]
[tools.cowsay.npm]
[tools.cowsay.pipx]
EOF

cat > /tmp/metapac-config.toml <<'EOF'
enabled_backends = ["npm", "pipx"]
EOF
cat > /tmp/metapac-cowsay.toml <<'EOF'
npm = { packages = ["cowsay"] }
pipx = { packages = ["cowsay"] }
EOF

mask_pipx() { mv "$PIPX_BIN" "$PIPX_BIN.masked"; }
unmask_pipx() { mv "$PIPX_BIN.masked" "$PIPX_BIN"; }
install_metapac() {
  mkdir -p "$HOME/.config/metapac/groups"
  cp /tmp/metapac-config.toml "$HOME/.config/metapac/config.toml"
  cp /tmp/metapac-cowsay.toml "$HOME/.config/metapac/groups/cowsay.toml"
}

mkdir -p /project && cd /project
cp /tmp/schema.toml schema.toml

mask_pipx
echo '=== depengine on host A (pipx masked, npm available)'
XDG_STATE_HOME=/root/state-a depengine install --schema schema.toml --no-manifest --no-catalog; echo "DEPENGINE_A_EXIT=$?"
npm ls -g --depth=0
XDG_STATE_HOME=/root/state-a depengine remove cowsay; echo "DEPENGINE_A_REMOVE_EXIT=$?"
unmask_pipx

echo '=== depengine on host B (pipx available), same schema'
XDG_STATE_HOME=/root/state-b depengine install --schema schema.toml --no-manifest --no-catalog; echo "DEPENGINE_B_EXIT=$?"
pipx list --short 2>/dev/null || pipx list
npm ls -g --depth=0
XDG_STATE_HOME=/root/state-b depengine status --schema schema.toml

# Reset the host before the metapac control.
XDG_STATE_HOME=/root/state-b depengine remove cowsay >/dev/null 2>&1
npm uninstall -g cowsay >/dev/null 2>&1
pipx uninstall cowsay >/dev/null 2>&1

mask_pipx
echo '=== metapac on host A (pipx masked, both backends enabled)'
install_metapac
metapac sync --no-confirm; echo "METAPAC_A_EXIT=$?"
npm ls -g --depth=0
unmask_pipx

echo '=== metapac on host B (pipx available, same group files, sync again)'
metapac sync --no-confirm; echo "METAPAC_B_EXIT=$?"
pipx list --short 2>/dev/null || pipx list
npm ls -g --depth=0
type -a cowsay
""",
    ),
    4: (
        "depengine_refuses_second_manager_installation",
        "After a preference change, depengine refuses a duplicate physical installation.",
        r"""
set -u
export HOME=/root
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.cowsay]
method_prefer = ["npm", "pipx"]
[tools.cowsay.npm]
[tools.cowsay.pipx]
EOF
echo '=== install with npm first'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "FIRST_INSTALL_EXIT=$?"
npm ls -g --depth=0
type -a cowsay
echo '=== switch preference to pipx first'
cat > schema.toml <<'EOF'
schema_version = 1
[tools.cowsay]
method_prefer = ["pipx", "npm"]
[tools.cowsay.npm]
[tools.cowsay.pipx]
EOF
depengine install --schema schema.toml --no-manifest --no-catalog; echo "SECOND_INSTALL_EXIT=$?"
echo '=== did pipx install a duplicate?'; pipx list --short 2>/dev/null || pipx list
echo '=== resolved commands'; type -a cowsay
echo '=== depengine status'; depengine status --schema schema.toml
""",
    ),
}


def build_depengine(dest: pathlib.Path) -> None:
    env = dict(os.environ, CGO_ENABLED="0")
    subprocess.run(["go", "build", "-o", str(dest), "."], cwd=REPO, env=env, check=True)


def run_scenario(script: str, binary: pathlib.Path) -> dict:
    cmd = [
        "docker", "run", "--rm", "-i",
        "-v", f"{binary}:/usr/local/bin/depengine:ro",
        IMAGE, "bash", "-s",
    ]
    proc = subprocess.run(cmd, input=script, text=True, capture_output=True, timeout=900)
    return {
        "exit_code": proc.returncode,
        "stdout": proc.stdout,
        "stderr": proc.stderr,
    }


def main() -> int:
    if shutil.which("docker") is None:
        print("docker is required", file=sys.stderr)
        return 2
    if subprocess.run(["docker", "image", "inspect", IMAGE], capture_output=True).returncode != 0:
        print(f"image {IMAGE} is missing; build docs/research/alternative-lifecycle-033/Dockerfile", file=sys.stderr)
        return 2

    selected = [int(arg) for arg in sys.argv[1:]] or sorted(SCENARIOS)
    observed: dict = {
        "image": IMAGE,
        "note": "Each scenario runs in a fresh container; outputs are raw transcripts.",
        "scenarios": {},
    }
    with tempfile.TemporaryDirectory() as tmp:
        binary = pathlib.Path(tmp) / "depengine"
        build_depengine(binary)
        for scenario_id in selected:
            name, description, script = SCENARIOS[scenario_id]
            print(f"running {scenario_id}: {name} ...", flush=True)
            observed["scenarios"][str(scenario_id)] = {
                "name": name,
                "description": description,
                **run_scenario(script, binary),
            }
            print(f"  exit {observed['scenarios'][str(scenario_id)]['exit_code']}")

    out = HERE / "observed.json"
    out.write_text(json.dumps(observed, indent=2) + "\n")
    print(f"wrote {out}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
