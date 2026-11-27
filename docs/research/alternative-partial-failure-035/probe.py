#!/usr/bin/env python3
"""Comparative probe: a manager that mutates, then reports failure.

The 033 comparison showed depengine and metapac diverging on interrupted
installs, but npm 9 removed its staging entry there, so no surviving
partially installed package existed. 019 already proved depengine reports an
unknown outcome on a real npm postinstall that writes an external marker and
exits 42. This probe runs the same fixture against metapac on one disposable
container so Gate C's surviving-partial-install branch can be compared.

Scenarios:

1. depengine: install fails with an unknown outcome, persists no success, and
   blocks the retry until `forget`.
2. depengine: after `forget`, does the retry reinstall or adopt the residue?
3. metapac: sync fails, then a second sync reports what, and what does clean
   remove?

Usage:
    python3 probe.py            # all scenarios
    python3 probe.py 3          # one scenario by id
"""

from __future__ import annotations

import json
import pathlib
import shutil
import subprocess
import sys

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[2]
IMAGE = "depengine-probe-035"

FIXTURE = r"""
set -u
export HOME=/root
mkdir -p /fixture && cd /fixture
cat > package.json <<'EOF'
{"name":"depengine-partial-failure-035","version":"1.2.3","bin":{"depengine-partial-failure-035":"cli.js"},"scripts":{"postinstall":"node postinstall.js"}}
EOF
cat > cli.js <<'EOF'
#!/usr/bin/env node
console.log('dummy');
EOF
cat > postinstall.js <<'EOF'
const fs = require('fs');
fs.appendFileSync('/tmp/partial-side-effect-035', `postinstall ran ${new Date().toISOString()} pid=${process.pid}\n`);
process.exit(42);
EOF
npm pack --pack-destination /tmp --ignore-scripts >/dev/null 2>&1; echo "PACK_EXIT=$?"
SHA=$(sha1sum /tmp/depengine-partial-failure-035-1.2.3.tgz | cut -d' ' -f1)
node - "$SHA" <<'EOF'
const fs = require('fs');
const p = require('/fixture/package.json');
const sha = process.argv[2];
p.dist = {tarball: 'http://127.0.0.1:4874/depengine-partial-failure-035/-/depengine-partial-failure-035-1.2.3.tgz', shasum: sha};
fs.writeFileSync('/tmp/packument.json', JSON.stringify({name: p.name, 'dist-tags': {latest: p.version}, versions: {[p.version]: p}}));
EOF
cat > /tmp/registry.js <<'EOF'
const http = require('http'), fs = require('fs');
const pack = fs.readFileSync('/tmp/packument.json');
const tgz = '/tmp/depengine-partial-failure-035-1.2.3.tgz';
http.createServer((req, res) => {
  if (req.url === '/depengine-partial-failure-035') { res.writeHead(200, {'content-type': 'application/json'}); res.end(pack); return; }
  if (req.url.startsWith('/depengine-partial-failure-035/-/')) { res.writeHead(200, {'content-type': 'application/octet-stream'}); fs.createReadStream(tgz).pipe(res); return; }
  res.writeHead(404); res.end();
}).listen(4874, '127.0.0.1');
EOF
node /tmp/registry.js & REGISTRY=$!
sleep 0.5
export NPM_CONFIG_REGISTRY=http://127.0.0.1:4874/
export npm_config_audit=false npm_config_fund=false npm_config_update_notifier=false npm_config_loglevel=error

inventory() {
  npm ls -g --depth=0 --json 2>/dev/null | node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>{try{const j=JSON.parse(s);console.log(Object.keys(j.dependencies||{}).join(','))}catch(e){console.log('unparsable')}})"
}
bin_present() { [ -e "$1/depengine-partial-failure-035" ] && echo yes || echo no; }
side_effects() { [ -f /tmp/partial-side-effect-035 ] && wc -l < /tmp/partial-side-effect-035 || echo 0; }
"""

SCENARIOS: dict[int, tuple[str, str, str]] = {
    1: (
        "depengine_unknown_outcome_blocks_retry",
        "A real npm postinstall writes an external marker and exits 42; depengine must not retry.",
        FIXTURE
        + r"""
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.partial]
[tools.partial.npm]
pkg = "depengine-partial-failure-035"
version = "1.2.3"
EOF
export npm_config_prefix=/root/npm-de npm_config_cache=/root/npm-cache-de
export XDG_STATE_HOME=/root/state-de XDG_CONFIG_HOME=/root/config-de XDG_CACHE_HOME=/root/cache-de
mkdir -p "$npm_config_prefix/lib/node_modules" "$XDG_STATE_HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME"

echo '=== npm inventory before'; inventory
echo '=== depengine install (postinstall exits 42)'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "INSTALL_EXIT=$?"echo '=== external side effects recorded'; echo "SIDE_EFFECTS=$(side_effects)"
echo '=== npm inventory after failure'; inventory
echo '=== npm binary on disk?'; bin_present "$npm_config_prefix/bin"
echo '=== depengine state tools'
node -e "const fs=require('fs');const s=JSON.parse(fs.readFileSync(process.env.XDG_STATE_HOME+'/depengine/state.json')||'{}');console.log(JSON.stringify({tools:Object.keys(s.tools||{}),attempts:Object.keys(s.install_attempts||{})}))" 2>&1 || echo STATE_UNREADABLE
echo '=== depengine audit'; depengine audit --schema schema.toml --json; echo "AUDIT_EXIT=$?"
echo '=== depengine retry without inspection'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "RETRY_EXIT=$?"
echo '=== side effects after blocked retry'; echo "SIDE_EFFECTS=$(side_effects)"
""",
    ),
    2: (
        "depengine_after_forget",
        "After an explicit forget, what does the next install do with the residue?",
        FIXTURE
        + r"""
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.partial]
[tools.partial.npm]
pkg = "depengine-partial-failure-035"
version = "1.2.3"
EOF
export npm_config_prefix=/root/npm-de npm_config_cache=/root/npm-cache-de
export XDG_STATE_HOME=/root/state-de XDG_CONFIG_HOME=/root/config-de XDG_CACHE_HOME=/root/cache-de
mkdir -p "$npm_config_prefix/lib/node_modules" "$XDG_STATE_HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME"

depengine install --schema schema.toml --no-manifest --no-catalog >/dev/null 2>&1; echo "INSTALL_EXIT=$?"
echo '=== residue after failure: inventory'; inventory
echo '=== residue after failure: binary'; bin_present "$npm_config_prefix/bin"
echo '=== forget'
depengine forget partial --json; echo "FORGET_EXIT=$?"
echo '=== install after forget'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "POST_FORGET_INSTALL_EXIT=$?"
echo '=== side effects after post-forget install'; echo "SIDE_EFFECTS=$(side_effects)"
echo '=== inventory after post-forget install'; inventory
echo '=== status'; depengine status --schema schema.toml --json; echo "STATUS_EXIT=$?"
""",
    ),
    3: (
        "metapac_same_fixture",
        "metapac sync against the same mutate-then-fail package; what survives and what does a retry claim?",
        FIXTURE
        + r"""
export npm_config_prefix=/root/npm-meta npm_config_cache=/root/npm-cache-meta
mkdir -p "$npm_config_prefix/lib/node_modules"
mkdir -p "$HOME/.config/metapac/groups"
printf 'enabled_backends = ["npm"]\n' > "$HOME/.config/metapac/config.toml"
printf 'npm = { packages = ["depengine-partial-failure-035@1.2.3"] }\n' > "$HOME/.config/metapac/groups/fixture.toml"

echo '=== npm inventory before'; inventory
echo '=== metapac sync (postinstall exits 42)'
metapac sync --no-confirm; echo "SYNC_EXIT=$?"echo '=== external side effects recorded'; echo "SIDE_EFFECTS=$(side_effects)"
echo '=== npm inventory after failed sync'; inventory
echo '=== npm binary on disk?'; bin_present "$npm_config_prefix/bin"
echo '=== metapac rerun (does it report the unfinished hook?)'
metapac sync --no-confirm; echo "RERUN_EXIT=$?"
echo '=== side effects after rerun'; echo "SIDE_EFFECTS=$(side_effects)"
echo '=== npm inventory after rerun'; inventory
echo '=== metapac unmanaged'
metapac unmanaged; echo "UNMANAGED_EXIT=$?"
echo '=== metapac clean (removes residue?)'
printf 'npm = { packages = [] }\n' > "$HOME/.config/metapac/groups/fixture.toml"
metapac clean --no-confirm; echo "CLEAN_EXIT=$?"
echo '=== npm inventory after clean'; inventory
echo '=== side effects after clean'; echo "SIDE_EFFECTS=$(side_effects)"
""",
    ),
}


def build_depengine(dest: pathlib.Path) -> None:
    import os

    env = dict(os.environ, CGO_ENABLED="0")
    subprocess.run(["go", "build", "-o", str(dest), "."], cwd=REPO, env=env, check=True)


def run_scenario(script: str, binary: pathlib.Path) -> dict:
    cmd = [
        "docker",
        "run",
        "--rm",
        "-i",
        "-v",
        f"{binary}:/usr/local/bin/depengine:ro",
        IMAGE,
        "bash",
        "-s",
    ]
    proc = subprocess.run(cmd, input=script, text=True, capture_output=True, timeout=900)
    return {
        "exit": proc.returncode,
        "stdout": proc.stdout,
        "stderr": proc.stderr,
    }


def main() -> int:
    if shutil.which("docker") is None:
        print("docker is required", file=sys.stderr)
        return 2
    if subprocess.run(["docker", "image", "inspect", IMAGE], capture_output=True).returncode != 0:
        subprocess.run(["docker", "build", "-t", IMAGE, str(HERE)], check=True)
    selected = [int(a) for a in sys.argv[1:]] or sorted(SCENARIOS)
    with __import__("tempfile").TemporaryDirectory() as tmp:
        binary = pathlib.Path(tmp) / "depengine"
        build_depengine(binary)
        observed = {"image": IMAGE, "scenarios": {}}
        for scenario_id in selected:
            name, description, script = SCENARIOS[scenario_id]
            print(f"=== scenario {scenario_id}: {name}", file=sys.stderr)
            observed["scenarios"][str(scenario_id)] = {
                "name": name,
                "description": description,
                "transcript": run_scenario(script, binary),
            }
    (HERE / "observed.json").write_text(json.dumps(observed, indent=2, sort_keys=True) + "\n")
    print(f"wrote {HERE / 'observed.json'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
