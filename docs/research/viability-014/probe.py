#!/usr/bin/env python3
"""A small real depengine policy observation; NOT competitor execution."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import tomllib


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--out", type=Path)
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    directory = Path(__file__).resolve().parent
    records = []
    with tempfile.TemporaryDirectory(prefix="depengine-014-") as temp:
        env = os.environ.copy()
        for key, suffix in (("HOME", "home"), ("XDG_CONFIG_HOME", "config"), ("XDG_STATE_HOME", "state")):
            path = Path(temp) / suffix
            path.mkdir()
            env[key] = str(path)
        for fixture_name, expected in (("cargo-first", ["cargo", "native"]), ("native-first", ["native", "cargo"])):
            fixture = directory / (fixture_name + ".toml")
            tomllib.loads(fixture.read_text(encoding="utf-8"))
            command = [str(binary), "why", "ripgrep", "--schema", str(fixture), "--no-catalog", "--no-manifest", "--json"]
            result = subprocess.run(command, env=env, capture_output=True, text=True, timeout=30, check=False)
            if result.returncode != 0:
                raise RuntimeError(f"why ({fixture_name}) exit {result.returncode}: {result.stderr}")
            payload = json.loads(result.stdout)["data"]
            methods = [c["kind"] for c in payload["candidates"]]
            if methods != expected:
                raise AssertionError(f"{fixture_name}: {methods} != {expected}")
            records.append({
                "fixture": fixture_name,
                "candidate_order": methods,
                "candidates": [{"method": c["kind"], "status": c["status"], "reason": c.get("reason_code")} for c in payload["candidates"]],
                "selected": {"method": payload["selected"]["kind"], "status": payload["selected"]["status"]} if payload.get("selected") else None,
            })
    availability = {name: shutil.which(name) is not None for name in ("metapac", "mpm", "pk", "mise")}
    revision = subprocess.run(["git", "-C", str(directory.parents[2]), "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
    binary_sha256 = hashlib.sha256(binary.read_bytes()).hexdigest()
    observed = {
        "source_revision": revision,
        "binary_sha256": binary_sha256,
        "scope": "real depengine why on local host; no installations or competitor execution",
        "fixtures": records,
        "competitor_executables_found": availability,
        "limits": ["host conditions refer to the current local host", "no competitor CLI run", "does not establish cross-manager version or safe lifecycle"],
    }
    content = json.dumps(observed, indent=2, ensure_ascii=False) + "\n"
    if args.out:
        args.out.write_text(content, encoding="utf-8")
    else:
        print(content, end="")


if __name__ == "__main__":
    main()
