#!/usr/bin/env python3
"""Real CLI probe: a failing before-install hook leaves a durable boundary.

The hook is a real shell command that appends to a file outside depengine state
and exits 1. npm is shadowed by a guard that records any invocation, so the
probe proves the adapter was never entered. Nothing outside the probe directory
is touched.

Usage:
    python3 probe.py /path/to/depengine-binary
Writes observed.json next to this script.
"""

from __future__ import annotations

import json
import os
import pathlib
import subprocess
import sys

HERE = pathlib.Path(__file__).resolve().parent


def call(argv, *, env, cwd):
    result = subprocess.run([str(a) for a in argv], cwd=cwd, env=env, text=True,
                            capture_output=True, check=False, timeout=120)
    return {"command": [str(a) for a in argv], "exit": result.returncode,
            "stdout": result.stdout, "stderr": result.stderr}


def main() -> int:
    binary = pathlib.Path(sys.argv[1]).resolve(strict=True)
    out = HERE / "run"
    if out.exists():
        raise SystemExit(f"{out} already exists; remove it first")
    for name in ("home", "config", "state", "cache", "temp", "bin", "work"):
        (out / name).mkdir(parents=True)
    (out / "npm-prefix" / "lib" / "node_modules").mkdir(parents=True)
    marker = out / "hook-side-effect.txt"
    npm_calls = out / "npm-calls.log"
    real_npm = subprocess.run(["which", "npm"], text=True, capture_output=True, check=True).stdout.strip()
    guard = out / "bin" / "npm"
    # Read-only observation is delegated so the adapter can reach its probe;
    # every mutating subcommand is refused and recorded. The failing hook runs
    # before the adapter, so no npm command is expected at all.
    guard.write_text(
        "#!/bin/sh\n"
        f'printf "%s\\n" "$*" >> "{npm_calls}"\n'
        'case " $* " in *" install "*|*" uninstall "*|*" update "*|*" add "*) exit 97;; esac\n'
        f'exec "{real_npm}" "$@"\n'
    )
    guard.chmod(0o755)
    env = dict(os.environ, HOME=str(out / "home"), XDG_CONFIG_HOME=str(out / "config"),
               XDG_STATE_HOME=str(out / "state"), XDG_CACHE_HOME=str(out / "cache"),
               TMPDIR=str(out / "temp"), PATH=str(out / "bin") + os.pathsep + os.environ["PATH"],
               npm_config_prefix=str(out / "npm-prefix"), npm_config_cache=str(out / "npm-cache"),
               npm_config_audit="false", npm_config_fund="false", npm_config_update_notifier="false",
               npm_config_loglevel="error", npm_config_fetch_retries="0", LC_ALL="C")
    work = out / "work"
    schema = work / "schema.toml"
    schema.write_text(
        "schema_version = 1\n"
        "[tools.probe.npm]\n"
        'pkg = "nonexistent-probe-package"\n'
        'version = "1.0.0"\n'
        'pre_install = { run = ["sh", "-c", "echo hook-ran >> ' + str(marker) + '; exit 1"] }\n'
    )

    install = call([binary, "install", "--schema", schema, "--no-manifest", "--no-catalog",
                    "--allow-arbitrary-code"], env=env, cwd=work)
    marker_after_first = len(marker.read_text().splitlines()) if marker.exists() else 0
    state_path = out / "state" / "depengine" / "state.json"
    persisted = json.loads(state_path.read_text()) if state_path.exists() else {}
    audit = call([binary, "audit", "--schema", schema, "--no-manifest", "--no-catalog", "--json"],
                 env=env, cwd=work)
    findings = json.loads(audit["stdout"])["data"]["findings"] if audit["stdout"] else []
    retry = call([binary, "install", "--schema", schema, "--no-manifest", "--no-catalog",
                  "--allow-arbitrary-code"], env=env, cwd=work)
    marker_after_retry = len(marker.read_text().splitlines()) if marker.exists() else 0
    forget = call([binary, "forget", "probe", "--json"], env=env, cwd=work)
    after_forget = call([binary, "install", "--schema", schema, "--no-manifest", "--no-catalog",
                         "--allow-arbitrary-code"], env=env, cwd=work)
    marker_after_forget = len(marker.read_text().splitlines()) if marker.exists() else 0

    checks = {
        "first install failed": install["exit"] == 1,
        "hook ran once": marker_after_first == 1,
        "adapter mutation never attempted": not any(
            token in (npm_calls.read_text() if npm_calls.exists() else "")
            for token in (" install ", " uninstall ", " update ", " add ")),
        "install not tracked as success": "probe" not in persisted.get("tools", {}),
        "attempt persisted": "probe" in persisted.get("install_attempts", {}),
        "audit reports unresolved attempt": any(f.get("code") == "E_INSTALL_ATTEMPT_UNRESOLVED" for f in findings),
        "audit does not tell the operator to install": not any(
            "install --only" in f.get("remediation", "") for f in findings),
        "retry refused": retry["exit"] == 3,
        "retry did not re-run the hook": marker_after_retry == 1,
        "forget released the attempt": forget["exit"] == 0,
        "explicit retry re-ran the hook": marker_after_forget == 2,
    }
    observed = {
        "scope": "real depengine CLI with a real failing before-install hook; npm observation delegated, mutation shadowed",
        "checks": checks,
        "summary": {"passed": sum(checks.values()), "total": len(checks)},
        "commands": {"install": install, "audit": audit, "retry": retry, "forget": forget,
                     "after_forget": after_forget},
        "limits": [
            "no package manager ran, so this is not a real-manager install test",
            "one Linux host, one schema, one hook command",
        ],
    }
    def normalize(value):
        prefix = str(out)
        if isinstance(value, str):
            return value.replace(prefix, "$RUN").replace(str(HERE.parents[2]), "$REPO")
        if isinstance(value, list):
            return [normalize(item) for item in value]
        if isinstance(value, dict):
            return {key: normalize(item) for key, item in value.items()}
        return value

    (HERE / "observed.json").write_text(json.dumps(normalize(observed), indent=2, sort_keys=True) + "\n")
    print(json.dumps(observed["summary"]))
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
