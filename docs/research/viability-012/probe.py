#!/usr/bin/env python3
"""Offline read-only depengine/format probe; NOT a competitor benchmark.

The only CLI executed is depengine `why`, using isolated XDG paths.
Competitor examples are checked as TOML syntax, not product semantics.
"""

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import tomllib
from measure import count


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[3])
    parser.add_argument("--out", type=Path)
    args = parser.parse_args()
    repo = args.repo.resolve()
    binary = args.binary.resolve(strict=True)
    fixtures = repo / "docs/research/viability-012/examples"
    fixture_names = sorted(path.name for path in fixtures.glob("*.toml"))
    for name in fixture_names:
        tomllib.loads((fixtures / name).read_text(encoding="utf-8"))

    with tempfile.TemporaryDirectory(prefix="depengine-012-readonly-") as tmp:
        env = os.environ.copy()
        for key, suffix in (("HOME", "home"), ("XDG_CONFIG_HOME", "xdg-config"), ("XDG_STATE_HOME", "xdg-state")):
            path = Path(tmp) / suffix
            path.mkdir()
            env[key] = str(path)
        cp = subprocess.run(
            [str(binary), "why", "ripgrep", "--schema", str(fixtures / "depengine-arch-priority.toml"),
             "--no-catalog", "--no-manifest", "--json"],
            env=env, capture_output=True, text=True, timeout=20, check=False,
        )
    if cp.returncode != 0:
        raise RuntimeError(f"why failed with {cp.returncode}: {cp.stderr}")
    report = json.loads(cp.stdout)["data"]
    candidates = report["candidates"]
    kinds = [entry["kind"] for entry in candidates]
    assert kinds == ["cargo", "native"], kinds
    result = {
        "experiment": "comparison-of-policy-expressibility; single real depengine read-only probe",
        "code_revision": count(repo)["revision"],
        "fixture_toml_parses": fixture_names,
        "competitor_execution": "not run; TOML syntax only, not product validation",
        "depengine": {
            "method_order": kinds,
            "candidates": [
                {"method": item["kind"], "status": item["status"], "reason_code": item.get("reason_code")}
                for item in candidates
            ],
            "selected": {key: report["selected"].get(key) for key in ("kind", "status")}
            if report.get("selected") else None,
        },
        "maintenance_surface": count(repo)["areas"],
        "limitations": [
            "No competitor command was executed.",
            "Host-dependent observation does not simulate Arch, Windows, or Termux.",
            "Physical line count is not a quality or performance metric.",
        ],
    }
    output = json.dumps(result, indent=2, ensure_ascii=False) + "\n"
    if args.out:
        args.out.write_text(output, encoding="utf-8")
    else:
        print(output, end="")


if __name__ == "__main__":
    main()
