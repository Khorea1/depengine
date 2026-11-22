#!/usr/bin/env python3
"""Read-only, reproducible depengine maintenance-surface inventory.

Counts tracked sources, not executable behavior or comparable competitor cost.
Uses git's index to avoid counting temporary artifacts. No network/host changes.
"""

import argparse
import json
from pathlib import Path
import subprocess


def count(repo: Path) -> dict:
    names = subprocess.check_output(
        ["git", "-C", str(repo), "ls-files", "-z"],
    ).decode("utf-8").split("\0")
    areas = {
        "internal_go_production": (0, 0),
        "internal_go_tests": (0, 0),
        "other_go_production": (0, 0),
        "other_go_tests": (0, 0),
        "curated_recipe_toml": (0, 0),
    }
    for name in names:
        if not name:
            continue
        if name.startswith("recipes/") and name.endswith(".toml"):
            category = "curated_recipe_toml"
        elif name.endswith(".go"):
            category = ("internal_go_" if name.startswith("internal/") else "other_go_") + (
                "tests" if name.endswith("_test.go") else "production"
            )
        else:
            continue
        path = repo / name
        if not path.is_file():
            raise FileNotFoundError(f"tracked file missing: {name}")
        file_count, line_count = areas[category]
        areas[category] = (file_count + 1, line_count + len(path.read_text(encoding="utf-8").splitlines()))
    revision = subprocess.check_output(
        ["git", "-C", str(repo), "rev-parse", "HEAD"], text=True,
    ).strip()
    return {
        "revision": revision,
        "method": "tracked files, physical line counts including blanks/comments; no complexity or runtime inference",
        "areas": {key: {"files": n, "physical_lines": lines} for key, (n, lines) in areas.items()},
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[3])
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    result = count(args.repo.resolve())
    payload = json.dumps(result, indent=2, ensure_ascii=False) + "\n"
    if args.output:
        args.output.write_text(payload, encoding="utf-8")
    else:
        print(payload, end="")


if __name__ == "__main__":
    main()
