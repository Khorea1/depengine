#!/usr/bin/env python3
"""Real npm postinstall-error probe with isolated prefix and loopback registry."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import threading
import urllib.parse

NAME = "depengine-partial-failure-019"
VERSION = "1.2.3"


def call(argv, *, env, cwd, timeout=30):
    try:
        result = subprocess.run([str(a) for a in argv], cwd=cwd, env=env,
                                text=True, capture_output=True, timeout=timeout, check=False)
    except subprocess.TimeoutExpired as exc:
        raise RuntimeError(f"command timed out: {argv}") from exc
    return {"command": [str(a) for a in argv], "exit": result.returncode,
            "stdout": result.stdout[-8000:], "stderr": result.stderr[-8000:]}


def main(binary: Path, outdir: Path):
    binary = binary.resolve(strict=True)
    outdir.mkdir(parents=True, exist_ok=False)
    for directory in ("home", "config", "state", "cache", "temp", "npm-prefix", "npm-cache",
                      "work", "package", "tarballs", "safe-bin", "pipx-home", "pipx-bin"):
        (outdir / directory).mkdir()
    (outdir / "npm-prefix" / "lib" / "node_modules").mkdir(parents=True)
    marker = outdir / "postinstall-side-effect.txt"
    blocked = outdir / "blocked-commands.log"
    pipx_calls = outdir / "pipx-calls.log"

    # Every destructive native command is forbidden, not just checked afterward.
    for name in ("apt-get", "apt", "dpkg", "sudo"):
        path = outdir / "safe-bin" / name
        path.write_text('#!/bin/sh\nprintf "%s %s\\n" "$0" "$*" >> "$DEPENGINE_019_BLOCKED"\nexit 86\n')
        path.chmod(0o755)
    # Allow real pipx read-only discovery, but prevent an accidental fallback install.
    pipx_path = subprocess.run(["which", "pipx"], text=True, capture_output=True, check=True).stdout.strip()
    pipx_guard = outdir / "safe-bin" / "pipx"
    pipx_guard.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$DEPENGINE_019_PIPX_CALLS"\n'
                          'case " $* " in *" install "*|*" inject "*|*" uninstall "*) '\
                          'printf "pipx mutation blocked\\n" >> "$DEPENGINE_019_BLOCKED"; exit 86;; esac\n'
                          f'exec "{pipx_path}" "$@"\n')
    pipx_guard.chmod(0o755)
    env = dict(os.environ, HOME=str(outdir / "home"), XDG_CONFIG_HOME=str(outdir / "config"),
               XDG_STATE_HOME=str(outdir / "state"), XDG_CACHE_HOME=str(outdir / "cache"),
               TMPDIR=str(outdir / "temp"), PATH=str(outdir / "safe-bin") + os.pathsep + os.environ["PATH"],
               DEPENGINE_019_MARKER=str(marker), DEPENGINE_019_BLOCKED=str(blocked),
               DEPENGINE_019_PIPX_CALLS=str(pipx_calls),
               npm_config_prefix=str(outdir / "npm-prefix"), npm_config_cache=str(outdir / "npm-cache"),
               npm_config_audit="false", npm_config_fund="false", npm_config_update_notifier="false",
               npm_config_loglevel="error", npm_config_fetch_retries="0",
               PIPX_HOME=str(outdir / "pipx-home"), PIPX_BIN_DIR=str(outdir / "pipx-bin"),
               PIP_DISABLE_PIP_VERSION_CHECK="1", LC_ALL="C")
    package = outdir / "package"
    # npm executes this controlled script after unpacking the package. The marker
    # is intentionally outside npm's own prefix to prove a real, visible effect.
    (package / "package.json").write_text(json.dumps({
        "name": NAME, "version": VERSION,
        "scripts": {"postinstall": "node postinstall.js"},
        "bin": {NAME: "cli.js"},
    }) + "\n")
    (package / "postinstall.js").write_text(
        "require('fs').writeFileSync(process.env.DEPENGINE_019_MARKER, 'postinstall-ran\\n');\n"
        "process.exit(42);\n")
    (package / "cli.js").write_text("#!/usr/bin/env node\nconsole.log('dummy');\n")
    (package / "cli.js").chmod(0o755)
    packed = call(["npm", "pack", package, "--json", "--ignore-scripts",
                   "--pack-destination", outdir / "tarballs"], env=env, cwd=outdir / "work", timeout=45)
    if packed["exit"]:
        raise RuntimeError("npm pack failed: " + json.dumps(packed))
    tarball = outdir / "tarballs" / json.loads(packed["stdout"])[0]["filename"]
    content = tarball.read_bytes()
    requests = []

    class Registry(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            resource = urllib.parse.unquote(urllib.parse.urlsplit(self.path).path).lstrip("/")
            requests.append(resource)
            base = f"http://127.0.0.1:{self.server.server_port}"
            if resource in (NAME, NAME + "/latest"):
                data = json.dumps({"name": NAME, "dist-tags": {"latest": VERSION},
                                   "versions": {VERSION: {"name": NAME, "version": VERSION,
                                   "scripts": {"postinstall": "node postinstall.js"},
                                   "hasInstallScript": True,
                                   "dist": {"tarball": f"{base}/{NAME}/-/{tarball.name}",
                                            "shasum": hashlib.sha1(content).hexdigest()}}}}).encode()
            elif resource == f"{NAME}/-/{tarball.name}":
                data = content
            else:
                self.send_response(404)
                self.end_headers()
                self.wfile.write(b"missing")
                return
            self.send_response(200)
            self.send_header("Content-Type", "application/json" if resource == NAME else "application/octet-stream")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

    server = ThreadingHTTPServer(("127.0.0.1", 0), Registry)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        env["npm_config_registry"] = f"http://127.0.0.1:{server.server_port}"
        env["PIP_INDEX_URL"] = env["npm_config_registry"]
        schema = outdir / "work" / "schema.toml"
        schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm", "pipx"]
[tools.probe]
method_only = ["npm", "pipx"]
npm = {{ pkg = "{NAME}", version = "{VERSION}" }}
pipx = {{ pkg = "{NAME}" }}
''')
        installed_before = call(["npm", "ls", "-g", "--depth=0", "--json"], env=env, cwd=outdir / "work")
        # Prove the secondary method was a viable candidate, not merely absent.
        why = call([binary, "why", "probe", "--schema", schema, "--no-catalog",
                    "--no-manifest", "--json"], env=env, cwd=outdir / "work")
        candidates = json.loads(why["stdout"])["data"]["candidates"] if why["exit"] == 0 else []
        pipx_candidate = next((c for c in candidates if c.get("kind") == "pipx"), {})
        attempt = call([binary, "install", "--schema", schema, "--no-catalog", "--no-manifest", "--json"],
                       env=env, cwd=outdir / "work", timeout=45)
        installed_after = call(["npm", "ls", "-g", "--depth=0", "--json"], env=env, cwd=outdir / "work")
        pipx_history = pipx_calls.read_text().splitlines() if pipx_calls.exists() else []
        npm_inventory = json.loads(installed_after["stdout"])
        persisted = json.loads((outdir / "state" / "depengine" / "state.json").read_text())
        # A real postinstall failure may cause npm to clean up its own package;
        # this must never be mistaken for proof of zero *external* effects.
        checks = {
            "npm initially empty": NAME not in json.loads(installed_before["stdout"]).get("dependencies", {}),
            "pipx was an eligible alternative": pipx_candidate.get("status") == "would_install",
            "real npm postinstall wrote side effect": marker.exists() and marker.read_text() == "postinstall-ran\n",
            "real install attempt failed": attempt["exit"] != 0,
            "npm postinstall error observed": "command sh -c node postinstall.js" in attempt["stderr"] and "exited 42" in attempt["stderr"],
            "unknown outcome reported": "install outcome unknown after invoking npm" in attempt["stderr"] and "inspect the package manager" in attempt["stderr"],
            "failed install was not tracked as success": "probe" not in persisted.get("tools", {}),
            "no pipx fallback install": not any("install" in line.split() for line in pipx_history),
            "no pipx environment created": not list((outdir / "pipx-home" / "venvs").glob("*")),
            "no native operations or pipx mutations": not blocked.exists(),
        }
        observed = {"scope": "real npm postinstall failure in sandbox; pipx read-only guarded",
                    "checks": checks, "summary": {"passed": sum(checks.values()), "total": len(checks)},
                    "npm_version": call(["npm", "--version"], env=env, cwd=outdir / "work")["stdout"].strip(),
                    "npm_inventory_after": npm_inventory.get("dependencies", {}).get(NAME),
                    "pipx_candidate_status": pipx_candidate.get("status"),
                    "pipx_calls": pipx_history,
                    "registry_requests": requests,
                    "limits": ["npm may roll back its own package, but cannot undo external postinstall effects",
                               "not a native-manager test", "not a demonstration of an actual duplicated installation"]}
        (outdir / "observed.json").write_text(json.dumps(observed, indent=2, sort_keys=True) + "\n")
        (outdir / "commands.json").write_text(json.dumps({"pack": packed, "why": why, "attempt": attempt,
                                  "inventory_before": installed_before, "inventory_after": installed_after},
                                 indent=2, sort_keys=True) + "\n")
        print(json.dumps(observed, indent=2, sort_keys=True), flush=True)
        if not all(checks.values()):
            raise AssertionError("one or more checks failed; see isolated run directory")
    finally:
        server.shutdown()
        server.server_close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("outdir", type=Path)
    options = parser.parse_args()
    main(options.binary, options.outdir)
