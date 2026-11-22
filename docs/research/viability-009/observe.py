#!/usr/bin/env python3
"""Read-only host observation for the depengine viability investigation.

Uses a temporary depengine home/state. Never runs install, upgrade, or remove
without --dry-run. Package-manager checks may read the host's package database.
"""

import argparse
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile


CASES = {
    "cargo-first": ["cargo", "native"],
    "native-first": ["native", "cargo"],
    "arch-cargo-first": ["cargo", "native"],
    "cargo-version-only": ["cargo", "native"],
}


def run(binary, arguments, environment, destination, allowed_codes=(0,)):
    command = [str(binary), *arguments]
    result = subprocess.run(command, env=environment, capture_output=True, text=True, check=False)
    destination.with_suffix(".stdout").write_text(result.stdout, encoding="utf-8")
    destination.with_suffix(".stderr").write_text(result.stderr, encoding="utf-8")
    if result.returncode not in allowed_codes:
        raise RuntimeError(f"{destination.name}: exit {result.returncode} ({' '.join(command)})")
    # Some depengine operations print diagnostic text before the JSON envelope.
    start = result.stdout.find("{\n")
    if start == -1:
        raise ValueError(f"{destination.name}: expected JSON envelope")
    return json.loads(result.stdout[start:])["data"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path, help="built depengine executable")
    parser.add_argument("output", type=Path, help="output folder outside the source checkout")
    args = parser.parse_args()
    binary = args.binary.expanduser().resolve(strict=True)
    output = args.output.expanduser().resolve()
    output.mkdir(parents=True, exist_ok=True)
    fixtures = Path(__file__).parent / "fixtures"
    summary = {
        "host": platform.platform(),
        "manager_binaries": {name: shutil.which(name) for name in ["cargo", "apt-get", "pacman", "scoop", "winget"]},
        "note": "host observations only, never an actual package installation",
        "cases": {},
    }
    with tempfile.TemporaryDirectory(prefix="depengine-viability-") as temp:
        env = dict(os.environ)
        for key, suffix in [("HOME", "home"), ("XDG_CONFIG_HOME", "config"), ("XDG_STATE_HOME", "state")]:
            location = Path(temp) / suffix
            location.mkdir()
            env[key] = str(location)
        for name, expected in CASES.items():
            schema = fixtures / f"{name}.toml"
            data = run(binary, ["why", "ripgrep", "--schema", str(schema), "--no-catalog", "--no-manifest", "--json"], env, output / f"{name}-why")
            actual = [item["kind"] for item in data["candidates"]]
            if actual != expected:
                raise AssertionError(f"{name}: {actual!r} != declared preference {expected!r}")
            summary["cases"][name] = {
                "candidates": [{"kind": c["kind"], "status": c["status"], "reason_code": c.get("reason_code"), "intent": c.get("intent")} for c in data["candidates"]],
                "selected": data.get("selected"),
            }
        schema = fixtures / "cargo-first.toml"
        status = run(binary, ["status", "--schema", str(schema), "--no-catalog", "--no-manifest", "--json"], env, output / "untracked-status")
        removal = run(binary, ["remove", "ripgrep", "--dry-run", "--schema", str(schema), "--json"], env, output / "untracked-remove-dry-run", allowed_codes=(1,))
        summary["untracked_status"] = status
        summary["untracked_remove_dry_run"] = {"expected_exit_code": 1, "result": removal}
    (output / "summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(json.dumps(summary, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
