#!/usr/bin/env python3
"""Exercise unlocked install recovery with real npm and a loopback registry.

Run on a disposable Linux host: python3 tests/platform/npm-recovery.py /path/to/depengine
No external registry, package dependencies, sudo, or global user config is needed.
"""

import argparse
import base64
import hashlib
import http.server
import io
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import tomllib


PACKAGE = "depengine-recovery-probe"
VERSION = "1.2.3"


def live_session_processes(sid):
    # The Go runner gives children their own process groups. A session, not
    # the CLI process group, bounds this fixture's descendants on Linux.
    result = subprocess.run(["ps", "-s", str(sid), "-o", "pid=,stat="],
                            capture_output=True, text=True, timeout=5)
    if result.returncode not in (0, 1) or result.stderr:
        raise RuntimeError(f"cannot inspect test session: {result.stderr}")
    return [int(pid) for pid, status in (line.split() for line in result.stdout.splitlines())
            if not status.startswith("Z")]


def wait_until(predicate, label, timeout=30):
    deadline = time.monotonic() + timeout
    while not predicate():
        if time.monotonic() >= deadline:
            raise RuntimeError(label)
        time.sleep(0.05)


def stop_session(process):
    def stopped():
        pids = live_session_processes(process.pid)
        for pid in pids:
            try:
                if os.getsid(pid) == process.pid:
                    os.kill(pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
        process.poll()
        return not pids

    wait_until(stopped, "test session did not terminate", timeout=10)
    process.wait(timeout=5)


def probe(binary, npm, node, root, interrupt):
    name = PACKAGE
    package = {"name": name, "version": VERSION,
               "scripts": {"postinstall": "node postinstall.js"}}
    # The real installer must see the durable fence BEFORE producing effects.
    script = b"""const fs = require('fs');
const p = process.env.PROBE_ROOT;
const state = JSON.parse(fs.readFileSync(p + '/state/depengine/state.json'));
if (!state.install_attempts || !state.install_attempts.probe) process.exit(91);
fs.appendFileSync(p + '/effects', 'postinstall\\n');
if (fs.existsSync(p + '/fail')) process.exit(42);
if (fs.existsSync(p + '/pause')) {
    fs.writeFileSync(p + '/paused.tmp', String(process.pid));
    fs.renameSync(p + '/paused.tmp', p + '/paused');
    const timer = setInterval(() => {
        if (fs.existsSync(p + '/release')) clearInterval(timer);
    }, 50);
}
"""
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as archive:
        for path, data in [("package.json", json.dumps(package).encode()),
                           ("postinstall.js", script)]:
            info = tarfile.TarInfo("package/" + path)
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))
    tgz = buf.getvalue()
    hits = []
    payload = b"#!/bin/sh\nexit 0\n"

    class Registry(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            hits.append(self.path)
            if self.path == "/" + name:
                data = json.dumps(packument).encode()
                content_type = "application/json"
            elif self.path == tarball_path:
                data, content_type = tgz, "application/octet-stream"
            elif self.path in ("/fallback", "/other"):
                data, content_type = payload, "application/octet-stream"
            else:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def log_message(self, *_):
            pass

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Registry) as server:
        url = f"http://127.0.0.1:{server.server_port}"
        tarball_path = f"/{name}/-/{name}-{VERSION}.tgz"
        package["dist"] = {"tarball": url + tarball_path,
                           "shasum": hashlib.sha1(tgz).hexdigest(),
                           "integrity": "sha512-" + base64.b64encode(hashlib.sha512(tgz).digest()).decode()}
        packument = {"name": name, "dist-tags": {"latest": VERSION},
                     "versions": {VERSION: package}}
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            for directory in ("home", "config", "state", "cache", "data", "tmp", "prefix", "fallback-bin", "other-bin"):
                (root / directory).mkdir()
            (root / "prefix" / "lib" / "node_modules").mkdir(parents=True)
            env = {"PATH": os.pathsep.join([str(Path(npm).parent), str(Path(node).parent), "/usr/bin", "/bin"]),
                   "HOME": str(root / "home"), "USERPROFILE": str(root / "home"),
                   "TMPDIR": str(root / "tmp"), "PROBE_ROOT": str(root), "LC_ALL": "C",
                   "NPM_CONFIG_PREFIX": str(root / "prefix"), "NPM_CONFIG_CACHE": str(root / "cache" / "npm"),
                   "NPM_CONFIG_USERCONFIG": str(root / "home" / ".npmrc"),
                   "NPM_CONFIG_GLOBALCONFIG": str(root / "prefix" / "etc" / "npmrc"),
                   "NPM_CONFIG_REGISTRY": url, "NPM_CONFIG_AUDIT": "false", "NPM_CONFIG_FUND": "false",
                   "NPM_CONFIG_UPDATE_NOTIFIER": "false", "NPM_CONFIG_FETCH_RETRIES": "0"}
            env.update({"XDG_" + key + "_HOME": str(root / key.lower()) for key in ("CONFIG", "STATE", "CACHE", "DATA")})
            schema = root / "schema.toml"
            schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm", "http"]
[tools.probe]
method_only = ["npm", "http"]
npm = {{ pkg = "{name}", version = "{VERSION}" }}
http = {{ url = "{url}/fallback", checksum = "sha256:{hashlib.sha256(payload).hexdigest()}", binary = "probe", extract_to = {json.dumps(str(root / 'fallback-bin'))} }}
[tools.other]
method_only = ["http"]
http = {{ url = "{url}/other", checksum = "sha256:{hashlib.sha256(payload).hexdigest()}", binary = "other", extract_to = {json.dumps(str(root / 'other-bin'))} }}
''')
            lock = root / "depengine.lock"
            state_path = root / "state" / "depengine" / "state.json"
            effects = root / "effects"
            fail = root / "fail"

            def run(args, expected=0):
                result = subprocess.run(args, env=env, cwd=root, text=True,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=90)
                print(f"$ {' '.join(map(str, args))}\n{result.stdout}exit={result.returncode}", flush=True)
                if result.returncode != expected:
                    raise RuntimeError(f"expected exit {expected}, got {result.returncode}")
                return result.stdout

            def read_state():
                return json.loads(state_path.read_text())

            def check(condition, label):
                if not condition:
                    raise RuntimeError(label)
                print("PASS: " + label, flush=True)

            install_args = [binary, "install", "--schema", str(schema), "--no-manifest", "--no-catalog"]

            def install(expected=0, frozen=False):
                args = install_args + ["--only", "probe"]
                if frozen:
                    args.append("--frozen-lockfile")
                run(args, expected)

            def npm_has_package():
                inventory = json.loads(run([npm, "ls", "-g", "--json", "--depth=0"]))
                return name in inventory.get("dependencies", {})

            run([npm, "--version"])
            run([node, "--version"])
            run([binary, "--version"])
            check(not npm_has_package(), "probe package initially absent from isolated npm inventory")
            why = json.loads(run([binary, "why", "probe", "--json", "--schema", str(schema),
                                  "--no-manifest", "--no-catalog"]))
            candidates = why["data"]["candidates"]
            check([(c["kind"], c["status"]) for c in candidates] ==
                  [("npm", "would_install"), ("http", "would_install")],
                  "npm and HTTP fallback are initially eligible in policy order")
            run(install_args + ["--only", "other"])
            other = root / "other-bin" / "other"
            check(other.read_bytes() == payload and "other" in read_state()["tools"],
                  "independent HTTP tool installed and tracked before npm attempt")
            snapshots = json.loads(run([binary, "undo", "--list", "--json"]))["data"]["snapshots"]
            empty_snapshot = next(s["path"] for s in snapshots if s["tools"] == 0)

            def check_pending():
                check(effects.read_text() == "postinstall\n", "one real postinstall effect behind durable fence")
                saved = read_state()
                check("probe" in saved.get("install_attempts", {}) and "probe" not in saved.get("tools", {}),
                      "interrupted or failed install retains attempt without claiming ownership")
                check(not lock.exists(), "unresolved install did not publish a lock")
                check("/fallback" not in hits, "no HTTP fallback after unknown mutation")
                install(3)
                check(effects.read_text() == "postinstall\n" and read_state() == saved,
                      "retry did not re-run postinstall or change state")
                check("/fallback" not in hits, "blocked retry did not reach fallback")
                for args in ([binary, "remove", "other", "--schema", str(schema)],
                             [binary, "remove", "--all", "--force"],
                             [binary, "undo", "--snapshot", empty_snapshot]):
                    message = run(args, 3)
                    check("unresolved install attempt" in message and "forget probe" in message
                          and read_state() == saved and other.read_bytes() == payload,
                          f"{args[1]} refuses mutation and preserves the independent HTTP tool")
                run([binary, "remove", "other", "--dry-run"])
                run([binary, "undo", "--list"])
                check(read_state() == saved and other.read_bytes() == payload,
                      "read-only removal preview and snapshot listing remain available")
                return saved

            if interrupt:
                pause, paused, release = (root / name for name in ("pause", "paused", "release"))
                pause.touch()
                # A file barrier in the real postinstall avoids timing-based kills.
                with (root / "interrupted.log").open("w+") as log:
                    print(f"$ {' '.join(install_args + ['--only', 'probe'])} (interrupt with SIGKILL)", flush=True)
                    process = subprocess.Popen(install_args + ["--only", "probe"], env=env, cwd=root,
                                               stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                    try:
                        wait_until(lambda: paused.exists() or process.poll() is not None,
                                   "postinstall did not reach pause barrier", timeout=90)
                        check(process.poll() is None and paused.exists(), "CLI alive at postinstall pause barrier")
                        hook_pid = int(paused.read_text())
                        check(hook_pid in live_session_processes(process.pid), "real postinstall is active in isolated session")
                        process.kill()  # SIGKILL only depengine, not npm or the hook.
                        check(process.wait(timeout=5) == -signal.SIGKILL, "depengine killed without graceful cleanup")
                        check(hook_pid in live_session_processes(process.pid), "postinstall survives depengine death")
                        saved = check_pending()
                        release.touch()
                        wait_until(lambda: not live_session_processes(process.pid), "npm session did not finish", timeout=90)
                        check(npm_has_package(), "orphaned real npm completed with package present")
                        install(3)
                        check(read_state() == saved and effects.read_text() == "postinstall\n"
                              and "/fallback" not in hits and not lock.exists(),
                              "retry still blocked after manager inventory reports package present")
                    finally:
                        stop_session(process)
                        log.seek(0)
                        print(log.read(), flush=True)
                pause.unlink()
                # Operator must clean up the untracked installation before forget.
                run([npm, "uninstall", "-g", name])
                check(not npm_has_package(), "manual npm removal cleared interrupted installation")
            else:
                fail.touch()
                install(1)
                check_pending()
                check(not npm_has_package(), "npm removed the failed package; external effect survives")
                fail.unlink()
            # Operator checks inventory and explicitly repairs the known fixture effect.
            effects.unlink()
            run([binary, "forget", "probe"])
            install()
            check(npm_has_package() and effects.read_text() == "postinstall\n", "explicit recovery installed real npm package")
            current = read_state()
            check("probe" not in current.get("install_attempts", {}) and current["tools"]["probe"]["method_kind"] == "npm",
                  "successful install releases attempt and records actual method")
            install()
            check(effects.read_text() == "postinstall\n" and not lock.exists(), "unlocked repeat is idempotent and does not write a lock")
            run([binary, "update", "--schema", str(schema), "--no-manifest", "--no-catalog"])
            before = lock.read_bytes()
            document = tomllib.loads(before.decode())
            entry = next(e for e in json.loads(document["universal_projection"])["entries"]
                         if e["tool"]["name"] == "probe")
            check(document["version"] == 2 and entry["candidate"]["method"] == "npm"
                  and entry["identity"]["version"] == VERSION, "update wrote v2 with the exact npm identity")
            install(frozen=True)
            check(effects.read_text() == "postinstall\n" and lock.read_bytes() == before, "frozen replay is idempotent and preserves lock")
            run([binary, "remove", "probe", "--schema", str(schema)])
            check(not npm_has_package() and "probe" not in read_state().get("tools", {}), "real removal releases npm package and tracking")
            run([binary, "undo", "--snapshot", empty_snapshot])
            check(not other.exists() and "other" not in read_state().get("tools", {}),
                  "undo resumes after explicit recovery and removes the HTTP tool")
            check(lock.read_bytes() == before and "/fallback" not in hits, "lock unchanged; fallback never executed")
        finally:
            server.shutdown()
            thread.join()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", help="path to the built depengine binary")
    parser.add_argument("--interrupt", action="store_true", help="kill depengine during a real npm postinstall")
    args = parser.parse_args()
    if not sys.platform.startswith("linux"):
        parser.error("this probe requires Linux")
    npm, node = shutil.which("npm"), shutil.which("node")
    if not npm or not node or (args.interrupt and not shutil.which("ps")):
        parser.error("npm and node are required; --interrupt also requires procps ps")
    with tempfile.TemporaryDirectory(prefix="depengine-npm-recovery-") as tmp:
        probe(str(Path(args.binary).resolve()), npm, node, Path(tmp), args.interrupt)
