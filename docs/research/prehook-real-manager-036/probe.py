#!/usr/bin/env python3
"""Real-manager probe: a successful before-hook followed by a failing npm install.

The hook appends to a file outside depengine state. The fixture package's npm
postinstall appends to another file and exits 42, so npm mutates, reports
failure, and removes its own package entry. The retry must be blocked at the
durable boundary: no second hook run and no second npm install.

Every npm invocation is logged by a wrapper that delegates read-only commands
and records mutating ones. Each run is a fresh `docker run --rm`.

Usage:
    python3 probe.py
Writes observed.json next to this script.
"""

from __future__ import annotations

import json
import pathlib
import shutil
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[2]
IMAGE = "depengine-probe-036-hooks"
NAME = "depengine-hook-probe-036"

SCRIPT = r"""
set -u
export HOME=/root
mkdir -p /fixture && cd /fixture
cat > package.json <<'EOF'
{"name":"depengine-hook-probe-036","version":"1.2.3","bin":{"depengine-hook-probe-036":"cli.js"},"scripts":{"postinstall":"node postinstall.js"}}
EOF
printf '#!/usr/bin/env node\nconsole.log("dummy");\n' > cli.js
cat > postinstall.js <<'EOF'
const fs = require('fs');
fs.appendFileSync('/tmp/npm-side-effect-036', 'postinstall\n');
process.exit(42);
EOF
npm pack --pack-destination /tmp --ignore-scripts >/dev/null 2>&1; echo "PACK_EXIT=$?"
SHA=$(sha1sum /tmp/depengine-hook-probe-036-1.2.3.tgz | cut -d' ' -f1)
node - "$SHA" <<'EOF'
const fs = require('fs');
const p = require('/fixture/package.json');
p.dist = {tarball: 'http://127.0.0.1:4875/depengine-hook-probe-036/-/depengine-hook-probe-036-1.2.3.tgz', shasum: process.argv[2]};
fs.writeFileSync('/tmp/packument.json', JSON.stringify({name: p.name, 'dist-tags': {latest: p.version}, versions: {[p.version]: p}}));
EOF
cat > /tmp/registry.js <<'EOF'
const http = require('http'), fs = require('fs');
const pack = fs.readFileSync('/tmp/packument.json');
const tgz = '/tmp/depengine-hook-probe-036-1.2.3.tgz';
http.createServer((req, res) => {
  if (req.url === '/depengine-hook-probe-036') { res.writeHead(200, {'content-type': 'application/json'}); res.end(pack); return; }
  if (req.url.startsWith('/depengine-hook-probe-036/-/')) { res.writeHead(200, {'content-type': 'application/octet-stream'}); fs.createReadStream(tgz).pipe(res); return; }
  res.writeHead(404); res.end();
}).listen(4875, '127.0.0.1');
EOF
node /tmp/registry.js & sleep 0.5

export npm_config_prefix=/root/npm-prefix npm_config_cache=/root/npm-cache
mkdir -p "$npm_config_prefix/lib/node_modules"
mkdir -p /root/bin
REAL_NPM=$(command -v npm)
cat > /root/bin/npm <<EOF
#!/bin/sh
printf '%s\n' "\$*" >> /root/npm-calls.log
exec "$REAL_NPM" "\$@"
EOF
chmod 755 /root/bin/npm
export PATH=/root/bin:$PATH
export NPM_CONFIG_REGISTRY=http://127.0.0.1:4875/
export npm_config_audit=false npm_config_fund=false npm_config_update_notifier=false npm_config_loglevel=error

mkdir -p /project && cd /project
cat > schema.toml <<EOF
schema_version = 1
[tools.hooked]
pre_install = { run = ["sh", "-c", "echo hook-ran >> /tmp/hook-side-effect-036"] }

[tools.hooked.npm]
pkg = "depengine-hook-probe-036"
version = "1.2.3"
EOF
export XDG_STATE_HOME=/root/state XDG_CONFIG_HOME=/root/config XDG_CACHE_HOME=/root/cache

hook_lines() { [ -f /tmp/hook-side-effect-036 ] && wc -l < /tmp/hook-side-effect-036 || echo 0; }
npm_runs() { if [ -f /root/npm-calls.log ]; then awk '/^install /{n++} END{print n+0}' /root/npm-calls.log; else echo 0; fi; }

echo '=== install (hook succeeds, npm postinstall fails)'
depengine install --schema schema.toml --no-manifest --no-catalog --allow-arbitrary-code; echo "INSTALL_EXIT=$?"
echo "HOOK_LINES=$(hook_lines)"
echo "NPM_INSTALL_RUNS=$(npm_runs)"
echo "NPM_SIDE_EFFECTS=$([ -f /tmp/npm-side-effect-036 ] && wc -l < /tmp/npm-side-effect-036 || echo 0)"
echo '=== durable state'
node -e "const fs=require('fs');const s=JSON.parse(fs.readFileSync('/root/state/depengine/state.json'));console.log('DURABLE_STATE='+JSON.stringify({tools:Object.keys(s.tools||{}),attempts:Object.keys(s.install_attempts||{})}))"

echo '=== retry'
depengine install --schema schema.toml --no-manifest --no-catalog --allow-arbitrary-code; echo "RETRY_EXIT=$?"
echo "HOOK_LINES_AFTER_RETRY=$(hook_lines)"
echo "NPM_INSTALL_RUNS_AFTER_RETRY=$(npm_runs)"
echo "NPM_SIDE_EFFECTS_AFTER_RETRY=$([ -f /tmp/npm-side-effect-036 ] && wc -l < /tmp/npm-side-effect-036 || echo 0)"

echo '=== forget and install again'
depengine forget hooked --json; echo "FORGET_EXIT=$?"
depengine install --schema schema.toml --no-manifest --no-catalog --allow-arbitrary-code >/dev/null 2>&1; echo "POST_FORGET_EXIT=$?"
echo "HOOK_LINES_AFTER_FORGET=$(hook_lines)"
echo "NPM_INSTALL_RUNS_AFTER_FORGET=$(npm_runs)"
"""


def build_depengine(dest: pathlib.Path) -> None:
    import os

    subprocess.run(["go", "build", "-o", str(dest), "."], cwd=REPO,
                   env=dict(os.environ, CGO_ENABLED="0"), check=True)


def main() -> int:
    if shutil.which("docker") is None:
        print("docker is required", file=sys.stderr)
        return 2
    if subprocess.run(["docker", "image", "inspect", IMAGE], capture_output=True).returncode != 0:
        subprocess.run(["docker", "build", "-t", IMAGE, str(HERE)], check=True)
    with tempfile.TemporaryDirectory() as tmp:
        binary = pathlib.Path(tmp) / "depengine"
        build_depengine(binary)
        proc = subprocess.run(
            ["docker", "run", "--rm", "-i", "-v", f"{binary}:/usr/local/bin/depengine:ro", IMAGE, "bash", "-s"],
            input=SCRIPT, text=True, capture_output=True, timeout=900,
        )
    transcript = proc.stdout
    def field(name: str) -> str:
        for line in transcript.splitlines():
            if line.startswith(name + "="):
                return line.split("=", 1)[1]
        return ""
    checks = {
        "install failed": field("INSTALL_EXIT") == "1",
        "hook ran once": field("HOOK_LINES") == "1",
        "npm install ran once": field("NPM_INSTALL_RUNS") == "1",
        "npm left an external effect": field("NPM_SIDE_EFFECTS") == "1",
        "tool not tracked and attempt persisted": field("DURABLE_STATE") == '{"tools":[],"attempts":["hooked"]}',
        "retry refused": field("RETRY_EXIT") == "3",
        "retry did not re-run the hook": field("HOOK_LINES_AFTER_RETRY") == "1",
        "retry did not re-run npm install": field("NPM_INSTALL_RUNS_AFTER_RETRY") == "1",
        "retry repeated no npm effect": field("NPM_SIDE_EFFECTS_AFTER_RETRY") == "1",
        "forget released the attempt": field("FORGET_EXIT") == "0",
        "explicit retry ran hook again": field("HOOK_LINES_AFTER_FORGET") == "2",
        "explicit retry ran npm again": field("NPM_INSTALL_RUNS_AFTER_FORGET") == "2",
    }
    observed = {
        "scope": "real npm 9.2.0 in a disposable node:18 container; successful before-hook, failing postinstall",
        "checks": checks,
        "summary": {"passed": sum(checks.values()), "total": len(checks)},
        "transcript": {"exit": proc.returncode, "stdout": transcript, "stderr": proc.stderr[-8000:]},
        "limits": [
            "npm removed its own package entry after the failed postinstall; the surviving effect is external",
            "one fixture, one manager, one container image",
        ],
    }
    (HERE / "observed.json").write_text(json.dumps(observed, indent=2, sort_keys=True) + "\n")
    print(json.dumps(observed["summary"]))
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
