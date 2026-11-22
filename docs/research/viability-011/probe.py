#!/usr/bin/env python3
"""Offline regression probe with Go overlays; never changes production files.

The baseline runs a proposed fail-closed contract against the current code
(expected red). The prototype overlays a temporary replacement for exactly
one end-of-install branch (targeted green, historical regressions expected).
Do not commit the prototype as a production fix.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[3]
TEST_VIRTUAL = ROOT / "internal/exec/viability_011_spike_test.go"
ATTEMPT = ROOT / "internal/exec/attempt.go"
FIXTURE = Path(__file__).with_name("contract_probe_test.go.fixture")
OLD = '''\tex.skipCandidate(ac, result, "failed", err.Error())
\tex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "error", err.Error())
\treturn nextMethod
}

type httpCredentialReference'''
NEW = '''\tex.failCandidate(ac, result, fmt.Sprintf("install failed; external effects unknown: %v", err))
\tex.logWarn(ac.toolCtx, "tool", "tool", ac.tool.Name, "method", ac.displayKind, "status", "failed", "error", result.Error)
\treturn finishTool
}

type httpCredentialReference'''
TESTS = (
    "TestViability011FailedInstallAfterMutationMustNotFallback",
    "TestViability011GenericInstallErrorMustDefaultToUnknownEffects",
    "TestViability011ResolutionErrorKeepsPreMutationFallback",
)


def execute(name, command, out, env):
    proc = subprocess.run(command, cwd=ROOT, env=env, text=True, capture_output=True, check=False)
    (out / f"{name}.log").write_text(proc.stdout + proc.stderr, encoding="utf-8")
    return {"exit": proc.returncode, "passes": re.findall(r"^--- PASS: (\S+)", proc.stdout, re.M),
            "failures": re.findall(r"^--- FAIL: (\S+)", proc.stdout, re.M)}


def overlay(path, replacements):
    path.write_text(json.dumps({"Replace": {str(k): str(v) for k, v in replacements.items()}}, sort_keys=True), encoding="utf-8")


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--output", type=Path, required=True, help="new directory for immutable logs/results")
    args = ap.parse_args()
    if not (ROOT / "go.mod").is_file() or not ATTEMPT.is_file() or not FIXTURE.is_file():
        raise SystemExit("The probe must reside in docs/research/viability-011/ of a depengine checkout")
    output = args.output.resolve()
    if output.exists():
        raise SystemExit("Refusing to overwrite existing output directory")
    output.mkdir(parents=True)
    results = {"baseline_sha256": hashlib.sha256(ATTEMPT.read_bytes()).hexdigest(),
               "source": "Go tests with temporary overlays; no package manager installations",
               "tests": list(TESTS), "runs": {}}
    env = dict(os.environ)
    env["GOTOOLCHAIN"] = "local"
    env["GOPROXY"] = "off"
    try:
        with tempfile.TemporaryDirectory(prefix="depengine-viability011-") as scratch:
            temp = Path(scratch)
            prototype = temp / "attempt.go"
            content = ATTEMPT.read_text(encoding="utf-8")
            if content.count(OLD) != 1:
                raise RuntimeError("Prototype anchor changed; stop rather than patch an unexpected implementation")
            prototype.write_text(content.replace(OLD, NEW, 1), encoding="utf-8")
            base_overlay = temp / "base-overlay.json"
            proto_overlay = temp / "prototype-overlay.json"
            overlay(base_overlay, {TEST_VIRTUAL: FIXTURE})
            overlay(proto_overlay, {TEST_VIRTUAL: FIXTURE, ATTEMPT: prototype})
            results["runs"]["baseline_contract"] = execute(
                "baseline_contract", ["go", "test", "-overlay=" + str(base_overlay), "./internal/exec", "-run", "^TestViability011", "-count=1", "-v"], output, env)
            results["runs"]["prototype_contract"] = execute(
                "prototype_contract", ["go", "test", "-overlay=" + str(proto_overlay), "./internal/exec", "-run", "^TestViability011", "-count=1", "-v"], output, env)
            results["runs"]["baseline_suite"] = execute(
                "baseline_suite", ["go", "test", "./internal/exec", "-count=1"], output, env)
            results["runs"]["prototype_suite"] = execute(
                "prototype_suite", ["go", "test", "-overlay=" + str(proto_overlay), "./internal/exec", "-count=1"], output, env)
        a, b = results["runs"]["baseline_contract"], results["runs"]["prototype_contract"]
        results["expected_red_green"] = (a["exit"] != 0 and a["failures"] == list(TESTS[:2])
                                          and a["passes"] == [TESTS[2]] and b["exit"] == 0
                                          and b["passes"] == list(TESTS)
                                          and results["runs"]["baseline_suite"]["exit"] == 0)
        results["prototype_is_production_ready"] = False
        results["note"] = "A passing targeted prototype does not certify the full executor: see prototype_suite failures."
        (output / "result.json").write_text(json.dumps(results, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print(json.dumps({"expected_red_green": results["expected_red_green"], "runs": results["runs"]}, indent=2))
        if not results["expected_red_green"]:
            raise SystemExit("Expected baseline/prototype behavior changed: inspect result.json and logs")
    except BaseException:
        # Do not silently delete outputs; preserve logs for forensic inspection.
        raise


if __name__ == "__main__":
    main()
