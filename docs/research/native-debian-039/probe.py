#!/usr/bin/env python3
"""Real native-manager probe on a disposable Debian container.

Real apt: clan detection, `why`, install, dpkg inventory, status/audit,
idempotent re-install, removal, and a declared package that does not exist.
Only the container is mutated.

Usage:
    python3 probe.py
Writes observed.json next to this script.
"""

from __future__ import annotations

import json
import os
import pathlib
import shutil
import subprocess
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[2]
IMAGE = "depengine-probe-039-debian"

SCRIPT = r"""
set -u
export HOME=/root
echo '=== package database update'
apt-get update >/dev/null 2>&1; echo "SYNC_EXIT=$?"

mkdir -p /project/ok && cd /project/ok
cat > schema.toml <<'EOF'
schema_version = 1
[tools.tree]
[tools.tree.native]
pkg = "tree"
EOF
export XDG_STATE_HOME=/root/state XDG_CONFIG_HOME=/root/config XDG_CACHE_HOME=/root/cache

echo '=== why before install'
depengine why tree --schema schema.toml --no-manifest --no-catalog --json | head -c 500; echo

echo '=== install tree (real apt)'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "INSTALL_EXIT=$?"
echo '=== dpkg inventory'
dpkg -s tree >/dev/null 2>&1; echo "DPKG_STATUS_EXIT=$?"
echo '=== tree binary'; command -v tree || echo MISSING_BINARY
echo '=== status'; depengine status --schema schema.toml --no-manifest --no-catalog --json; echo "STATUS_EXIT=$?"
echo '=== audit'; depengine audit --schema schema.toml --no-manifest --no-catalog --json; echo "AUDIT_EXIT=$?"

echo '=== install again (idempotent)'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "REINSTALL_EXIT=$?"

echo '=== remove tree (real apt)'
depengine remove tree --schema schema.toml; echo "REMOVE_EXIT=$?"
echo '=== dpkg inventory after remove'
dpkg -s tree >/dev/null 2>&1; echo "DPKG_STATUS_AFTER_EXIT=$?"
echo '=== tracked state after remove'
if [ -f /root/state/depengine/state.json ] && grep -q '"tools": {}' /root/state/depengine/state.json; then echo STATE_AFTER_REMOVE=empty; else echo STATE_AFTER_REMOVE=other; fi

mkdir -p /project/missing && cd /project/missing
cat > schema.toml <<'EOF'
schema_version = 1
[tools.missing]
[tools.missing.native]
pkg = "depengine-nonexistent-package-039"
EOF
echo '=== install a package that does not exist'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "MISSING_EXIT=$?"
echo '=== durable state after missing install'
if [ -f /root/state/depengine/state.json ] && grep -q '"tools": {}' /root/state/depengine/state.json && ! grep -q 'install_attempts' /root/state/depengine/state.json; then echo STATE_AFTER_MISSING=empty; else echo STATE_AFTER_MISSING=other; fi
"""


def build_depengine(dest: pathlib.Path) -> None:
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
    out = proc.stdout
    def field(name: str) -> str:
        for line in out.splitlines():
            if line.startswith(name + "="):
                return line.split("=", 1)[1]
        return ""

    checks = {
        "package database update succeeded": field("SYNC_EXIT") == "0",
        "real install exited 0": field("INSTALL_EXIT") == "0",
        "dpkg reports the package": field("DPKG_STATUS_EXIT") == "0",
        "binary is on PATH": field("MISSING_BINARY") == "",
        "status exited 0": field("STATUS_EXIT") == "0",
        "audit exited 0": field("AUDIT_EXIT") == "0",
        "second install is idempotent": field("REINSTALL_EXIT") == "0",
        "real remove exited 0": field("REMOVE_EXIT") == "0",
        "dpkg no longer reports the package": field("DPKG_STATUS_AFTER_EXIT") != "0",
        "state has no tracked tool after remove": field("STATE_AFTER_REMOVE") == "empty",
        "missing package was skipped": field("MISSING_EXIT") == "0" and "missing: skipped" in (out + proc.stderr),
        "missing package left no tracked or pending install": field("STATE_AFTER_MISSING") == "empty",
    }
    observed = {
        "scope": "real apt/dpkg in a disposable Debian bookworm container; only the container is mutated",
        "checks": checks,
        "summary": {"passed": sum(checks.values()), "total": len(checks)},
        "transcript": {"exit": proc.returncode, "stdout": out, "stderr": proc.stderr[-8000:]},
        "limits": [
            "one Debian container, one small package, root inside the container",
            "no cross-state, version-pin, source-backed or batch native scenarios",
        ],
    }
    (HERE / "observed.json").write_text(json.dumps(observed, indent=2, sort_keys=True) + "\n")
    print(json.dumps(observed["summary"]))
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
