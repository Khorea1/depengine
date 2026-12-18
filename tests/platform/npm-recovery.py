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
REPLACEMENT_VERSIONS = ("1.2.3", "1.2.4", "1.2.5")


def package_archive(name, version, script):
    """Build one fixture tarball with a postinstall that runs `script`."""
    package = {"name": name, "version": version,
               "scripts": {"postinstall": "node postinstall.js"}}
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as archive:
        for path, data in [("package.json", json.dumps(package).encode()),
                           ("postinstall.js", script)]:
            info = tarfile.TarInfo("package/" + path)
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))
    return package, buf.getvalue()


def new_registry():
    """Serve a mutable path->(bytes, content_type) table on loopback."""
    assets, hits = {}, []

    class Registry(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            hits.append(self.path)
            if self.path not in assets:
                self.send_error(404)
                return
            data, content_type = assets[self.path]
            self.send_response(200)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def log_message(self, *_):
            pass

    return http.server.ThreadingHTTPServer(("127.0.0.1", 0), Registry), assets, hits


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


def probe(binary, npm, node, root, interrupt, adapter, peer):
    name = PACKAGE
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
    package, tgz = package_archive(name, VERSION, script)
    payload = b"#!/bin/sh\nexit 0\n"
    server, assets, hits = new_registry()

    with server:
        url = f"http://127.0.0.1:{server.server_port}"
        tarball_path = f"/{name}/-/{name}-{VERSION}.tgz"
        package["dist"] = {"tarball": url + tarball_path,
                           "shasum": hashlib.sha1(tgz).hexdigest(),
                           "integrity": "sha512-" + base64.b64encode(hashlib.sha512(tgz).digest()).decode()}
        packument = {"name": name, "dist-tags": {"latest": VERSION},
                     "versions": {VERSION: package}}
        assets["/" + name] = (json.dumps(packument).encode(), "application/json")
        assets[tarball_path] = (tgz, "application/octet-stream")
        assets["/fallback"] = (payload, "application/octet-stream")
        assets["/other"] = (payload, "application/octet-stream")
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
            env.update(adapter)
            env.update({"XDG_" + key + "_HOME": str(root / key.lower()) for key in ("CONFIG", "STATE", "CACHE", "DATA")})
            schema = root / "schema.toml"
            schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm", "http"]
[tools.probe]
method_only = ["npm", "http"]
npm = {{ pkg = "{name}", version = "{VERSION}" }}
http = {{ url = "{url}/fallback", checksum = "sha256:{hashlib.sha256(payload).hexdigest()}", binary = "probe", extract_to = {json.dumps(str(root / 'fallback-bin'))}, sudo_required = false }}
[tools.other]
method_only = ["http"]
http = {{ url = "{url}/other", checksum = "sha256:{hashlib.sha256(payload).hexdigest()}", binary = "other", extract_to = {json.dumps(str(root / 'other-bin'))}, sudo_required = false }}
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
            expected_effects = "postinstall\n"
            if peer is not None:
                # Replay the exact same bytes with the other implementation.
                original = env.copy()
                for key in adapter:
                    del env[key]
                env.update(peer)
                install(frozen=True)
                expected_effects += "postinstall\n"
                check(npm_has_package() and effects.read_text() == expected_effects and lock.read_bytes() == before,
                      "other adapter installed the absent target from the unchanged frozen lock")
                env = original
                run([binary, "remove", "probe", "--schema", str(schema)])
                check(not npm_has_package() and "/fallback" not in hits,
                      "original adapter removed the peer's tracked installation")

            # An unauthorized project hook must not reach either the shell or npm.
            blocked = root / "blocked.toml"
            blocked.write_text(f'''schema_version = 1
[tools.probe]
method_only = ["npm"]
npm = {{ pkg = "{name}", version = "{VERSION}" }}
pre_install = {{ run = ["touch", "unauthorized"] }}
''')
            denied = run([binary, "install", "--no-manifest", "--no-catalog", "--schema", str(blocked)], 1)
            check("allow-arbitrary-code" in denied and not (root / "unauthorized").exists()
                  and not npm_has_package(), "policy denied the hook and installation before mutation")

            # Simulate a package installed outside depengine, in this prefix only.
            run([npm, "install", "-g", f"{name}@{VERSION}", "--ignore-scripts"])
            install(frozen=True)
            check(read_state()["tools"]["probe"].get("observed_only") and effects.read_text() == expected_effects,
                  "pre-existing package was neither adopted nor reinstalled")
            run([binary, "remove", "probe", "--schema", str(schema)], 1)
            check(npm_has_package() and read_state()["tools"]["probe"].get("observed_only"),
                  "removal refused for externally owned package")
            return entry, effects.read_text()
        finally:
            server.shutdown()
            thread.join()


def replacement_probe(binary, npm, node, root, adapter):
    """Crash inside a real replacement install and prove fail-closed recovery."""
    name = PACKAGE
    old, new, failed = REPLACEMENT_VERSIONS

    def fence_script(version, boundary):
        expect = "replacement" if boundary == "replacement" else "attempt"
        return f"""const fs = require('fs');
const p = process.env.PROBE_ROOT;
const state = JSON.parse(fs.readFileSync(p + '/state/depengine/state.json'));
const attempt = state.install_attempts && state.install_attempts.probe;
const replacement = state.replacement_transactions && state.replacement_transactions.probe;
if ('{expect}' === 'replacement' ? !(replacement && !attempt) : !(attempt && !replacement)) process.exit(91);
fs.appendFileSync(p + '/effects', 'postinstall-{version}\\n');
if (fs.existsSync(p + '/fail-{version}')) process.exit(42);
if (fs.existsSync(p + '/pause-{version}')) {{
    fs.writeFileSync(p + '/paused-{version}.tmp', String(process.pid));
    fs.renameSync(p + '/paused-{version}.tmp', p + '/paused-{version}');
    const timer = setInterval(() => {{
        if (fs.existsSync(p + '/release')) clearInterval(timer);
    }}, 50);
}}
""".encode()

    packages, tarballs = {}, {}
    for version in REPLACEMENT_VERSIONS:
        boundary = "attempt" if version == old else "replacement"
        packages[version], tarballs[version] = package_archive(
            name, version, fence_script(version, boundary))
    server, assets, hits = new_registry()
    with server:
        url = f"http://127.0.0.1:{server.server_port}"
        for version in REPLACEMENT_VERSIONS:
            tarball_path = f"/{name}/-/{name}-{version}.tgz"
            tgz = tarballs[version]
            packages[version]["dist"] = {
                "tarball": url + tarball_path,
                "shasum": hashlib.sha1(tgz).hexdigest(),
                "integrity": "sha512-" + base64.b64encode(hashlib.sha512(tgz).digest()).decode(),
            }
            assets[tarball_path] = (tgz, "application/octet-stream")
        assets["/" + name] = (json.dumps({
            "name": name, "dist-tags": {"latest": failed},
            "versions": packages,
        }).encode(), "application/json")
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            for directory in ("home", "config", "state", "cache", "data", "tmp", "prefix"):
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
            env.update(adapter)
            env.update({"XDG_" + key + "_HOME": str(root / key.lower()) for key in ("CONFIG", "STATE", "CACHE", "DATA")})
            schema = root / "schema.toml"
            lock = root / "depengine.lock"
            state_path = root / "state" / "depengine" / "state.json"
            effects = root / "effects"
            release = root / "release"

            def write_schema(version):
                schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.probe]
method_only = ["npm"]
npm = {{ pkg = "{name}", version = "{version}" }}
''')

            def run(args, expected=0):
                result = subprocess.run(args, env=env, cwd=root, text=True,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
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

            def npm_version():
                inventory = json.loads(run([npm, "ls", "-g", "--json", "--depth=0"]))
                return inventory.get("dependencies", {}).get(name, {}).get("version", "")

            def lock_entry():
                document = tomllib.loads(lock.read_text())
                return document, next(e for e in json.loads(document["universal_projection"])["entries"]
                                      if e["tool"]["name"] == "probe")

            install_args = [binary, "install", "--schema", str(schema), "--no-manifest", "--no-catalog"]
            update_args = [binary, "update", "--schema", str(schema), "--no-manifest", "--no-catalog"]
            upgrade_args = [binary, "upgrade", "--schema", str(schema), "--no-manifest", "--no-catalog",
                            "--force", "--only", "probe"]

            run([npm, "--version"])
            run([node, "--version"])
            run([binary, "--version"])
            write_schema(old)
            run(install_args + ["--only", "probe"])
            check(npm_version() == old and effects.read_text() == f"postinstall-{old}\n",
                  "baseline npm install records one tracked version and one hook effect")
            run(update_args)
            document, entry = lock_entry()
            check(document["version"] == 2 and entry["identity"]["version"] == old,
                  "update pinned the installed version as a v2 target")
            write_schema(new)
            run(update_args)
            document, entry = lock_entry()
            check(entry["identity"]["version"] == new, "schema change retargeted the v2 lock")
            pinned_lock = lock.read_bytes()

            (root / f"pause-{new}").touch()
            with (root / "interrupted.log").open("w+") as log:
                print(f"$ {' '.join(upgrade_args)} (interrupt with SIGKILL)", flush=True)
                process = subprocess.Popen(upgrade_args, env=env, cwd=root,
                                           stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                try:
                    paused = root / f"paused-{new}"
                    wait_until(lambda: paused.exists() or process.poll() is not None,
                               "replacement postinstall did not reach pause barrier", timeout=120)
                    check(process.poll() is None and paused.exists(), "CLI alive at replacement install boundary")
                    hook_pid = int(paused.read_text())
                    check(hook_pid in live_session_processes(process.pid),
                          "real replacement postinstall is active in isolated session")
                    process.kill()
                    check(process.wait(timeout=5) == -signal.SIGKILL,
                          "depengine killed without graceful cleanup at replacement boundary")
                    check(hook_pid in live_session_processes(process.pid),
                          "replacement postinstall survives depengine death")
                    saved = read_state()
                    tx = saved["replacement_transactions"]["probe"]
                    check(tx["journal"]["phase"] == "installing" and "probe" not in saved.get("install_attempts", {}),
                          "durable replacement WAL records the installing phase and released the attempt marker")
                    check(npm_version() != old, "tracked old version was removed before the interrupted install")
                    check(lock.read_bytes() == pinned_lock, "interrupted replacement did not rewrite the lock")
                    check(effects.read_text() == f"postinstall-{old}\npostinstall-{new}\n",
                          "each version's hook ran exactly once before the kill")
                    why = json.loads(run([binary, "why", "probe", "--json", "--schema", str(schema),
                                          "--no-manifest", "--no-catalog"]))
                    check([r["reason_code"] for r in why["data"].get("recovery", [])] ==
                          ["replacement_recovery_pending"],
                          "why reports the replacement recovery boundary instead of probing candidates")
                    for args in ([binary, "remove", "probe", "--schema", str(schema)],
                                 [binary, "remove", "--all", "--force"],
                                 [binary, "forget", "probe"]):
                        message = run(args, 3)
                        check("replacement" in message and read_state() == saved and lock.read_bytes() == pinned_lock,
                              f"{args[1]} refuses while the replacement WAL is unresolved")
                    run([binary, "undo", "--list"])
                    check(read_state() == saved, "snapshot listing remains available under a replacement WAL")
                    release.touch()
                    wait_until(lambda: not live_session_processes(process.pid),
                               "orphaned npm session did not finish", timeout=120)
                    check(npm_version() == new, "orphaned real npm completed the replacement target")
                    completed_effects = effects.read_text()
                    run(install_args + ["--only", "probe"])
                    current = read_state()
                    check("probe" not in current.get("replacement_transactions", {})
                          and current["tools"]["probe"]["version"] == new,
                          "recovery recorded the externally completed install without replaying it")
                    check(effects.read_text() == completed_effects, "recovery did not re-run the completed postinstall")
                    check(lock.read_bytes() == pinned_lock, "recovery preserved the pinned lock")
                    run(upgrade_args)
                    check(read_state() == current, "upgrade after recovery finds nothing to replace")
                finally:
                    stop_session(process)
                    log.seek(0)
                    print(log.read(), flush=True)

            # A failed replacement install leaves both identities absent; recovery
            # may retry the install, but never while the failure is still present.
            write_schema(failed)
            run(update_args)
            document, entry = lock_entry()
            check(entry["identity"]["version"] == failed, "second retarget pinned the next version")
            failed_lock = lock.read_bytes()
            (root / f"fail-{failed}").touch()
            run(upgrade_args, 1)
            saved = read_state()
            tx = saved["replacement_transactions"]["probe"]
            check(tx["journal"]["phase"] == "installing" and npm_version() == "",
                  "failed replacement install keeps the WAL and leaves no installed identity")
            why = json.loads(run([binary, "why", "probe", "--json", "--schema", str(schema),
                                  "--no-manifest", "--no-catalog"]))
            check([r["reason_code"] for r in why["data"].get("recovery", [])] ==
                  ["replacement_recovery_pending"], "failed replacement stays fenced")
            # Recovery refuses to retry while the recorded failure is still
            # observable, so the boundary is reported rather than hidden.
            run(install_args + ["--only", "probe"], 3)
            check(read_state()["replacement_transactions"]["probe"]["journal"]["phase"] == "installing"
                  and lock.read_bytes() == failed_lock,
                  "retry with the failure still present does not publish the target")
            (root / f"fail-{failed}").unlink()
            run(install_args + ["--only", "probe"])
            current = read_state()
            check("probe" not in current.get("replacement_transactions", {})
                  and current["tools"]["probe"]["version"] == failed and npm_version() == failed,
                  "recovery retried the absent install and committed the exact target")
            # The failed install is not replayed until recovery runs it again:
            # one effect from the failed upgrade, one from the fenced retry, one
            # from the retry that finally verified the target.
            attempts = effects.read_text().count(f"postinstall-{failed}\n")
            check(attempts == 3,
                  "recovery re-ran the failed hook on retry and once more on success")
            check(lock.read_bytes() == failed_lock, "recovered retry preserved the pinned lock")
            run([binary, "remove", "probe", "--schema", str(schema)])
            check(npm_version() == "" and "probe" not in read_state().get("tools", {}),
                  "removal after replacement recovery releases the package and tracking")
            check("/fallback" not in hits, "replacement scenario never used a fallback source")
            return lock_entry()[1], effects.read_text()
        finally:
            server.shutdown()
            thread.join()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", help="path to the built depengine binary")
    parser.add_argument("--interrupt", action="store_true", help="kill depengine during a real npm postinstall")
    parser.add_argument("--replace", action="store_true",
                        help="kill depengine inside a real replacement install and verify recovery")
    parser.add_argument("--compare-lua", action="store_true",
                        help="repeat with adapters/npm.lua and compare the npm lock entry and real script effects")
    args = parser.parse_args()
    if not sys.platform.startswith("linux"):
        parser.error("this probe requires Linux")
    npm, node = shutil.which("npm"), shutil.which("node")
    needs_ps = args.interrupt or args.replace
    if not npm or not node or (needs_ps and not shutil.which("ps")):
        parser.error("npm and node are required; --interrupt and --replace also require procps ps")

    def exercise(adapter, peer=None):
        binary = str(Path(args.binary).resolve())
        with tempfile.TemporaryDirectory(prefix="depengine-npm-recovery-") as tmp:
            if args.replace:
                return replacement_probe(binary, npm, node, Path(tmp), adapter)
            return probe(binary, npm, node, Path(tmp), args.interrupt, adapter, peer)

    if args.compare_lua:
        source = Path(__file__).resolve().parents[2] / "adapters" / "npm.lua"
        digest = "sha256:" + hashlib.sha256(source.read_bytes()).hexdigest()
        lua = {"DEPENGINE_LUA_ADAPTER": str(source), "DEPENGINE_LUA_ADAPTER_SHA256": digest}
        print(f"Comparing built-in npm and external npm adapter {digest}", flush=True)
        baseline = exercise({}, lua)
        external = exercise(lua, {})
        if external != baseline:
            raise RuntimeError(f"npm parity mismatch: Go={baseline!r} Lua={external!r}")
        print("PASS: Go and Lua produced the same npm lock entry and postinstall effects")
    else:
        exercise({})
