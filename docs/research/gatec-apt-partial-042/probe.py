#!/usr/bin/env python3
"""Gate C: a manager that leaves its own package entry behind.

The 035 comparison used npm 9, which removes its staging entry after a failed
install, so the "surviving partial installation" branch of Gate C stayed
unmeasured. This probe packs a Debian package whose postinst appends an attempt
line and exits 42, serves it from a local apt repository, and runs depengine,
metapac 0.10.3 and plain apt against it in disposable containers.

dpkg keeps a failed package as `iF install ok half-configured`: the files are
unpacked, the configuration did not complete. That is a surviving manager
inventory entry, not just an external side effect.

Scenarios:

1. depengine: the failing install, its durable attempt, `audit`, `why`, the
   blocked retry, then what `forget` actually authorizes.
2. metapac: the same failing sync, a second sync, `unmanaged`, and `clean`.
3. plain apt: the same install twice, as the manager-behavior control.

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
IMAGE = "depengine-probe-042"

FIXTURE = r"""
set -u
export DEBIAN_FRONTEND=noninteractive
rm -rf /fixture /srv/repo
mkdir -p /fixture/pkg/DEBIAN /fixture/pkg/usr/share/doc/depgatec /srv/repo
cat > /fixture/pkg/DEBIAN/control <<'EOF'
Package: depgatec
Version: 1.0.0
Architecture: all
Maintainer: depengine probe <probe@example.invalid>
Section: misc
Priority: optional
Description: mutate-then-fail fixture for Gate C
EOF
cat > /fixture/pkg/DEBIAN/postinst <<'EOF'
#!/bin/sh
set -e
mkdir -p /var/lib/depgatec
echo "configure $(date +%s%N) pid=$$" >> /var/lib/depgatec/attempts
exit 42
EOF
chmod 0755 /fixture/pkg/DEBIAN/postinst
echo "fixture payload" > /fixture/pkg/usr/share/doc/depgatec/README
dpkg-deb --build --root-owner-group /fixture/pkg /srv/repo/depgatec_1.0.0_all.deb >/dev/null
cd /srv/repo && dpkg-scanpackages . /dev/null > Packages 2>/dev/null
echo 'deb [trusted=yes] file:/srv/repo ./' > /etc/apt/sources.list.d/local.list
apt-get update -qq

pkg_status() { dpkg-query -W -f='${db:Status-Abbrev} ${Status}\n' depgatec 2>&1 || echo absent; }
attempts() { [ -f /var/lib/depgatec/attempts ] && wc -l < /var/lib/depgatec/attempts || echo 0; }
"""

SCENARIOS: dict[int, tuple[str, str, str]] = {
    1: (
        "depengine_surviving_partial_install",
        "A real apt postinst leaves dpkg half-configured; what does depengine do before and after forget?",
        FIXTURE
        + r"""
mkdir -p /project && cd /project
cat > schema.toml <<'EOF'
schema_version = 1
[tools.depgatec]
method_only = ["native"]
[tools.depgatec.native]
pkg = "depgatec"
EOF
export XDG_STATE_HOME=/root/state-de XDG_CONFIG_HOME=/root/config-de XDG_CACHE_HOME=/root/cache-de

echo '=== depengine install (postinst exits 42)'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "INSTALL_EXIT=$?"
echo '=== dpkg status after failure'; pkg_status
echo '=== postinst attempts after failure'; echo "ATTEMPTS=$(attempts)"
echo '=== durable state'
cat "$XDG_STATE_HOME/depengine/state.json"; echo
echo '=== status'; depengine status --schema schema.toml --json; echo "STATUS_EXIT=$?"
echo '=== audit'; depengine audit --schema schema.toml --json; echo "AUDIT_EXIT=$?"
echo '=== why'; depengine why depgatec --schema schema.toml --json; echo "WHY_EXIT=$?"
echo '=== retry without inspection'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "RETRY_EXIT=$?"
echo '=== postinst attempts after blocked retry'; echo "ATTEMPTS=$(attempts)"
echo '=== forget'; depengine forget depgatec --json; echo "FORGET_EXIT=$?"
echo '=== install after forget'
depengine install --schema schema.toml --no-manifest --no-catalog; echo "POST_FORGET_INSTALL_EXIT=$?"
echo '=== postinst attempts after post-forget install'; echo "ATTEMPTS=$(attempts)"
echo '=== dpkg status after post-forget install'; pkg_status
""",
    ),
    2: (
        "metapac_same_fixture",
        "metapac sync against the same half-configured package; what does a second sync claim, and what does clean remove?",
        FIXTURE
        + r"""
mkdir -p "$HOME/.config/metapac/groups"
printf 'enabled_backends = ["apt"]\n' > "$HOME/.config/metapac/config.toml"
printf 'apt = { packages = ["depgatec"] }\n' > "$HOME/.config/metapac/groups/fixture.toml"

echo '=== base-image packages before metapac'
dpkg-query -W -f='${binary:Package} ${Status}\n' ca-certificates dpkg-dev 2>&1
echo '=== metapac sync (postinst exits 42)'
metapac sync --no-confirm; echo "SYNC_EXIT=$?"
echo '=== dpkg status after failed sync'; pkg_status
echo '=== postinst attempts after failed sync'; echo "ATTEMPTS=$(attempts)"
echo '=== second metapac sync'
metapac sync --no-confirm; echo "RERUN_EXIT=$?"
echo '=== postinst attempts after rerun'; echo "ATTEMPTS=$(attempts)"
echo '=== metapac unmanaged'; metapac unmanaged; echo "UNMANAGED_EXIT=$?"
echo '=== metapac clean with an empty group'
printf 'apt = { packages = [] }\n' > "$HOME/.config/metapac/groups/fixture.toml"
metapac clean --no-confirm; echo "CLEAN_EXIT=$?"
echo '=== dpkg status after clean'; pkg_status
echo '=== base-image packages after clean'
dpkg-query -W -f='${binary:Package} ${Status}\n' ca-certificates dpkg-dev 2>&1 || true
echo '=== postinst attempts after clean'; echo "ATTEMPTS=$(attempts)"
""",
    ),
    3: (
        "plain_apt_control",
        "The same package installed twice by apt itself: the manager-behavior control.",
        FIXTURE
        + r"""
echo '=== apt install #1'
apt-get install -y depgatec; echo "APT1_EXIT=$?"
echo '=== dpkg status after first install'; pkg_status
echo '=== postinst attempts after first install'; echo "ATTEMPTS=$(attempts)"
echo '=== apt install #2'
apt-get install -y depgatec; echo "APT2_EXIT=$?"
echo '=== dpkg status after second install'; pkg_status
echo '=== postinst attempts after second install'; echo "ATTEMPTS=$(attempts)"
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
