#!/usr/bin/env python3
"""Black-box depengine lifecycle and fallback probe using isolated fake managers.

The subprocess PATH contains *only* generated cargo/npm executable stubs. The
stubs write JSON inventories, never touch Cargo, npm, APT or other host state.
This is a behavioral simulator, not an integration test of real package tools.
"""

import argparse
import json
import os
from pathlib import Path
import platform
import subprocess
import sys


STUB = '''
import json
import os
from pathlib import Path
import sys

manager = Path(sys.argv[0]).name
args = sys.argv[1:]
root = Path(os.environ["DEMO_MANAGER_ROOT"])
root.mkdir(parents=True, exist_ok=True)
path = root / f"{manager}-inventory.json"
entries = json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}
with (root / "events.jsonl").open("a", encoding="utf-8") as f:
    f.write(json.dumps({"manager": manager, "argv": args}) + "\\n")

if manager == "cargo" and args[:2] == ["install", "--list"]:
    for pkg, version in sorted(entries.items()):
        print(f"{pkg} v{version}:\\n    {pkg}")
    sys.exit(0)
if manager == "npm" and args[:1] in (["ls"], ["list"]):
    print(json.dumps({"dependencies": {p: {"version": v} for p, v in entries.items()}}))
    sys.exit(0)

if args and args[0] == "install":
    pkg = args[-1]
    version = "1.2.3"
    if manager == "cargo" and "--version" in args:
        version = args[args.index("--version") + 1]
    if manager == "npm" and "@" in pkg:
        pkg, version = pkg.rsplit("@", 1)
    failure = os.environ.get(f"DEMO_{manager.upper()}_FAIL", "")
    if failure == "before":
        print(f"simulated {manager} failure before mutation", file=sys.stderr)
        sys.exit(19)
    entries[pkg] = version
    path.write_text(json.dumps(entries, sort_keys=True), encoding="utf-8")
    if failure == "after":
        print(f"simulated {manager} failure AFTER mutation", file=sys.stderr)
        sys.exit(19)
    print(f"simulated {manager}: installed {pkg} {version}")
    sys.exit(0)

if args and args[0] == "uninstall":
    pkg = args[-1]
    if pkg not in entries:
        print(f"{manager}: not installed", file=sys.stderr)
        sys.exit(20)
    del entries[pkg]
    path.write_text(json.dumps(entries, sort_keys=True), encoding="utf-8")
    print(f"simulated {manager}: removed {pkg}")
    sys.exit(0)
print(f"Unexpected fake {manager} argv: {args}", file=sys.stderr)
sys.exit(21)
'''


def _read_json_document(output: str):
    # Some CLI paths print informational text before the JSON envelope.
    for start in (output.find("{\n"), output.find("[\n")):
        if start >= 0:
            try:
                return json.loads(output[start:])
            except json.JSONDecodeError:
                pass
    return None


class Scenario:
    def __init__(self, root: Path, binary: Path, *, npm: bool, cargo: bool, methods=("cargo", "npm")):
        self.root = root
        root.mkdir(parents=True, exist_ok=True)
        self.bin_dir = root / "bin"
        self.bin_dir.mkdir()
        self.manager_dir = root / "manager"
        self.manager_dir.mkdir()
        self.work_dir = root / "work"
        self.work_dir.mkdir()
        for folder in ("home", "config", "state", "cache", "tmp"):
            (root / folder).mkdir()
        self.binary = binary
        # Deliberately do not inherit per-user DEPENGINE, manager, or runtime
        # environment overrides from the parent process.
        self.env = {
            "HOME": str(root / "home"),
            "XDG_CONFIG_HOME": str(root / "config"),
            "XDG_STATE_HOME": str(root / "state"),
            "XDG_CACHE_HOME": str(root / "cache"),
            "TMPDIR": str(root / "tmp"),
            "DEMO_MANAGER_ROOT": str(self.manager_dir),
            "PATH": str(self.bin_dir),
            "LC_ALL": "C",
        }
        for manager, present in (("cargo", cargo), ("npm", npm)):
            if present:
                stub = self.bin_dir / manager
                stub.write_text(f"#!{sys.executable}\n" + STUB, encoding="utf-8")
                stub.chmod(0o700)
        self.schema = self.work_dir / "schema.toml"
        self.set_methods(methods)
        self.calls = []

    def set_methods(self, methods):
        cfg = ["schema_version = 1", "", "[tools.probe]", "method_only = [" + ", ".join(json.dumps(x) for x in methods) + "]"]
        for manager in methods:
            cfg += ["", f"[tools.probe.{manager}]", 'pkg = "viability-probe"', 'version = "1.2.3"']
        self.schema.write_text("\n".join(cfg) + "\n", encoding="utf-8")

    def call(self, command, *, env_extra=None):
        args = [str(self.binary), command]
        if command == "why":
            args += ["probe", "--schema", str(self.schema), "--no-catalog", "--no-manifest", "--json"]
        elif command in ("install", "status"):
            args += ["--schema", str(self.schema), "--no-catalog", "--no-manifest", "--json"]
        elif command == "remove-dry":
            args = [str(self.binary), "remove", "probe", "--schema", str(self.schema), "--dry-run", "--json"]
        elif command == "remove":
            args += ["probe", "--schema", str(self.schema), "--json"]
        else:
            raise ValueError(command)
        env = dict(self.env)
        env.update(env_extra or {})
        res = subprocess.run(args, cwd=self.work_dir, env=env, text=True, capture_output=True, timeout=35, check=False)
        document = _read_json_document(res.stdout)
        item = {"operation": command, "exit": res.returncode, "json": document, "stderr": res.stderr}
        self.calls.append(item)
        return item

    def events(self):
        path = self.manager_dir / "events.jsonl"
        return [json.loads(row) for row in path.read_text(encoding="utf-8").splitlines()] if path.exists() else []

    def inventory(self):
        return {m: json.loads(path.read_text(encoding="utf-8")) if path.exists() else {} for m in ("cargo", "npm") for path in [self.manager_dir / f"{m}-inventory.json"]}

    def save(self):
        for num, call in enumerate(self.calls):
            (self.root / f"{num:02d}-{call['operation']}.json").write_text(json.dumps(call, indent=2) + "\n", encoding="utf-8")
        (self.root / "events.json").write_text(json.dumps(self.events(), indent=2) + "\n", encoding="utf-8")


def command_data(call):
    doc = call["json"]
    if not isinstance(doc, dict) or doc.get("version") != 1:
        raise RuntimeError(f"Missing depengine JSON response for {call['operation']}: {call['stderr'][:500]}")
    return doc["data"]


def summaries(scenario):
    return {
        "commands": [{"command": c["operation"], "exit": c["exit"],
                      "data": c["json"].get("data") if isinstance(c["json"], dict) else None}
                     for c in scenario.calls],
        "events": scenario.events(),
        "inventories": scenario.inventory(),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path, help="prebuilt depengine binary")
    parser.add_argument("output", type=Path, help="new output folder, outside the repository")
    parser.add_argument("--cases", nargs="+", choices=[
        "tracked", "unavailable", "failure-before", "failure-after",
        "preference-change", "preexisting", "drift",
    ], help="run selected scenarios (default: all)")
    args = parser.parse_args()
    selected = set(args.cases or [
        "tracked", "unavailable", "failure-before", "failure-after",
        "preference-change", "preexisting", "drift",
    ])
    binary = args.binary.resolve(strict=True)
    output = args.output.resolve()
    if output.exists():
        raise SystemExit("Output directory must not exist (avoid deleting existing evidence)")
    output.mkdir(parents=True)

    results = {"host": platform.platform(), "binary": "depengine (caller-supplied)",
               "model": "real depengine CLI; fake cargo/npm inventories; isolated HOME/XDG/PATH", "scenarios": {}}

    # B: A successful tracked lifecycle survives multiple independently started CLI processes.
    if "tracked" in selected:
        case = Scenario(output / "tracked", binary, npm=False, cargo=True, methods=("cargo",))
        install = case.call("install")
        assert install["exit"] == 0 and command_data(install)["tools"][0]["status"] == "installed"
        status = case.call("status")
        assert status["exit"] == 0 and command_data(status)[0]["status"] == "installed"
        assert command_data(status)[0]["method"] == "cargo" and command_data(status)[0]["version"] == "1.2.3"
        dry = case.call("remove-dry")
        assert dry["exit"] == 0 and case.inventory()["cargo"] == {"viability-probe": "1.2.3"}
        remove = case.call("remove")
        assert remove["exit"] == 0 and command_data(remove)["removed"] == ["probe"]
        final = case.call("status")
        assert final["exit"] == 0 and command_data(final)[0]["status"] == "missing"
        assert case.inventory()["cargo"] == {}
        case.save()
        results["scenarios"]["tracked"] = summaries(case)

    # A/C: first preferred manager is unavailable; depengine must choose next.
    if "unavailable" in selected:
        case = Scenario(output / "unavailable", binary, npm=True, cargo=False)
        why = case.call("why")
        assert why["exit"] == 0 and [c["kind"] for c in command_data(why)["candidates"]] == ["cargo", "npm"]
        run = case.call("install")
        case.save()
        results["scenarios"]["unavailable"] = summaries(case)

    # C: first preferred manager returns an error before or after inventory mutation.
    for mode in ("before", "after"):
        if f"failure-{mode}" not in selected:
            continue
        case = Scenario(output / f"failure-{mode}", binary, npm=True, cargo=True)
        why = case.call("why")
        assert why["exit"] == 0
        fail = case.call("install", env_extra={"DEMO_CARGO_FAIL": mode})
        case.call("status")
        before_removal = case.inventory()
        case.call("remove")
        case.call("status")
        case.save()
        results["scenarios"][f"failure-{mode}"] = {
            **summaries(case), "before_removal_inventory": before_removal
        }

    # C: change preference after a recorded installation. This tests whether
    # choosing a new priority implies an implicit migration or duplication.
    if "preference-change" in selected:
        case = Scenario(output / "preference-change", binary, npm=True, cargo=True)
        assert case.call("install")["exit"] == 0
        case.set_methods(("npm", "cargo"))
        case.call("why")
        case.call("status")
        before_second_install = case.inventory()
        case.call("install")
        case.call("status")
        case.save()
        results["scenarios"]["preference-change"] = {
            **summaries(case), "before_second_install_inventory": before_second_install
        }

    # B: externally pre-existing Cargo entry but no depengine state.
    if "preexisting" in selected:
        case = Scenario(output / "preexisting", binary, npm=False, cargo=True, methods=("cargo",))
        (case.manager_dir / "cargo-inventory.json").write_text('{"viability-probe":"1.2.3"}', encoding="utf-8")
        case.call("why")
        case.call("status")
        case.call("remove-dry")
        case.save()
        results["scenarios"]["preexisting"] = summaries(case)

    # B: a tracked Cargo installation drifts after external mutation, and removal is requested.
    if "drift" in selected:
        case = Scenario(output / "drift", binary, npm=False, cargo=True, methods=("cargo",))
        assert case.call("install")["exit"] == 0
        (case.manager_dir / "cargo-inventory.json").write_text('{"viability-probe":"9.9.9"}', encoding="utf-8")
        case.call("status")
        case.call("remove-dry")
        case.save()
        results["scenarios"]["drift"] = summaries(case)

    (output / "summary.json").write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
    # A stable, compact evidence file can be committed without usernames,
    # timestamps, transient paths, or the noisy platform-dependent stderr.
    brief = {}
    for name, result in results["scenarios"].items():
        commands = []
        for row in result["commands"]:
            data = row["data"]
            entry = {"command": row["command"], "exit": row["exit"]}
            if isinstance(data, list):
                entry["status"] = [v.get("status") for v in data]
            elif isinstance(data, dict):
                if "tools" in data:
                    entry["installed_via"] = [v.get("method") for v in data["tools"] if v.get("status") == "installed"]
                if "candidates" in data:
                    entry["candidate_status"] = [f"{v['kind']}:{v['status']}" for v in data["candidates"]]
                    entry["selected"] = data.get("selected", {}).get("kind")
                if "removed" in data:
                    entry["removed"] = data["removed"]
                    entry["failed"] = data["failed"]
            commands.append(entry)
        record = {
            "commands": commands,
            "mutations": [v for v in result["events"] if v["argv"] and
                          (v["argv"][0] in ("install", "uninstall")) and
                          v["argv"][:2] != ["install", "--list"]],
            "final_inventory": result["inventories"],
        }
        for key in ("before_removal_inventory", "before_second_install_inventory"):
            if key in result:
                record[key] = result[key]
        brief[name] = record
    (output / "observed.json").write_text(json.dumps(brief, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(brief, indent=2))


if __name__ == "__main__":
    main()
