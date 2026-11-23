#!/usr/bin/env python3
"""Real pipx probe: install must not replace a package another tool tracks.

Fully isolated: own HOME/XDG roots, PIPX_HOME/PIPX_BIN_DIR, pip cache, local
PEP 503 index on loopback, and a logging pipx wrapper. No system package
manager or public index is used.
"""
import argparse
import base64
import hashlib
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import shutil
import subprocess
import sys
import threading
import zipfile

NAME = 'depengine-shared-target-026'
DIST = 'depengine_shared_target_026'
MANAGED_VERSION = '1.2.3'
OTHER_VERSION = '2.0.0'


def build_wheel(directory, version):
    wheel = directory / f'{DIST}-{version}-py3-none-any.whl'
    files = {
        'shared_target_026/__init__.py': f'__version__ = "{version}"\n\ndef main():\n    print("{version}")\n'.encode(),
        f'{DIST}-{version}.dist-info/METADATA': f'Metadata-Version: 2.1\nName: {NAME}\nVersion: {version}\n'.encode(),
        f'{DIST}-{version}.dist-info/WHEEL': b'Wheel-Version: 1.0\nGenerator: probe\nRoot-Is-Purelib: true\nTag: py3-none-any\n',
        f'{DIST}-{version}.dist-info/entry_points.txt': f'[console_scripts]\n{NAME} = shared_target_026:main\n'.encode(),
    }
    record = []
    with zipfile.ZipFile(wheel, 'w') as archive:
        for path, data in files.items():
            archive.writestr(path, data)
            digest = base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b'=').decode()
            record.append(f'{path},sha256={digest},{len(data)}')
        record.append(f'{DIST}-{version}.dist-info/RECORD,,')
        archive.writestr(f'{DIST}-{version}.dist-info/RECORD', '\n'.join(record) + '\n')
    return wheel


def main(binary, root):
    binary = binary.resolve(strict=True)
    pipx = shutil.which('pipx')
    if not pipx:
        raise SystemExit('pipx is required for this probe')
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state', 'cache', 'temp', 'pip-cache', 'pipx-home',
                 'pipx-bin', 'safe-bin', 'work', 'wheels'):
        (root / name).mkdir()
    blocklog = root / 'blocked-system.log'
    for cmd in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew', 'choco', 'winget'):
        shim = root / 'safe-bin' / cmd
        shim.write_text('#!/bin/sh\nprintf "blocked\\n" >> "$DEPENGINE_026_BLOCKED"\nexit 86\n')
        shim.chmod(0o755)
    pipxlog = root / 'pipx-calls.log'
    wrapper = root / 'safe-bin' / 'pipx'
    wrapper.write_text(f'#!/bin/sh\nprintf "%s\\n" "$*" >> "{pipxlog}"\nexec "{pipx}" "$@"\n')
    wrapper.chmod(0o755)

    env = dict(os.environ,
               HOME=str(root / 'home'), XDG_CONFIG_HOME=str(root / 'config'),
               XDG_STATE_HOME=str(root / 'state'), XDG_CACHE_HOME=str(root / 'cache'),
               PIP_CACHE_DIR=str(root / 'pip-cache'),
               PIPX_HOME=str(root / 'pipx-home'), PIPX_BIN_DIR=str(root / 'pipx-bin'),
               PIPX_DEFAULT_PYTHON=sys.executable, PIP_NO_INPUT='1', PIP_DISABLE_PIP_VERSION_CHECK='1',
               TMPDIR=str(root / 'temp'),
               PATH=str(root / 'safe-bin') + os.pathsep + os.environ['PATH'],
               DEPENGINE_026_BLOCKED=str(blocklog), LC_ALL='C')
    operations, checks = [], {}

    def run(label, argv, timeout=240):
        p = subprocess.run([str(a) for a in argv], env=env, cwd=root / 'work',
                           capture_output=True, text=True, timeout=timeout, check=False)
        operations.append({'name': label, 'exit': p.returncode,
                           'stdout': p.stdout[-5000:], 'stderr': p.stderr[-5000:]})
        return p

    def check(label, condition):
        checks[label] = bool(condition)
        print('CHECK', label, bool(condition), flush=True)
        if not condition:
            raise AssertionError(f'{label}: {json.dumps(operations[-2:], indent=2)}')

    wheel1 = build_wheel(root / 'wheels', MANAGED_VERSION)
    wheel2 = build_wheel(root / 'wheels', OTHER_VERSION)

    def page(handler, body):
        handler.send_response(200)
        handler.send_header('Content-Type', 'text/html')
        handler.send_header('Content-Length', str(len(body)))
        handler.end_headers()
        if handler.command != 'HEAD':
            handler.wfile.write(body)

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_HEAD(self):
            self.do_GET()

        def do_GET(self):
            path = self.path.split('?')[0]
            base = f'http://127.0.0.1:{self.server.server_port}'
            if path.startswith('/files/'):
                target = root / 'wheels' / Path(path).name
                if not target.exists():
                    self.send_response(404)
                    self.end_headers()
                    return
                content = target.read_bytes()
                self.send_response(200)
                self.send_header('Content-Type', 'application/octet-stream')
                self.send_header('Content-Length', str(len(content)))
                self.end_headers()
                if self.command != 'HEAD':
                    self.wfile.write(content)
                return
            if NAME in path:
                links = ''.join(
                    f'<a href="{base}/files/{wheel.name}">{version}</a>\n'
                    for wheel, version in ((wheel1, MANAGED_VERSION), (wheel2, OTHER_VERSION))
                )
                page(self, f'<html><body>\n{links}</body></html>'.encode())
                return
            page(self, f'<html><body><a href="/simple/{NAME}/">{NAME}</a></body></html>'.encode())

    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        index = f'http://127.0.0.1:{server.server_port}/simple'
        schema = root / 'work' / 'schema.toml'
        schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["pipx"]
[tools.primary]
method_only = ["pipx"]
pipx = {{ pkg = "{NAME}", version = "{MANAGED_VERSION}", index_url = "{index}" }}
[tools.alias]
method_only = ["pipx"]
pipx = {{ pkg = "{NAME}", version = "{OTHER_VERSION}", index_url = "{index}" }}
''')

        def dep(label, action, target=None, expected=0, extra=()):
            args = [str(binary), action]
            if action in ('remove', 'forget', 'why', 'status'):
                args.append(target or 'primary')
            args += ['--json']
            if action != 'forget':
                args += ['--schema', str(schema)]
            if action in ('install', 'why', 'status'):
                args += ['--no-manifest']
                if action != 'status':
                    args += ['--no-catalog']
            if action == 'install' and target:
                args += ['--only', target]
            args += list(extra)
            p = run(label, args)
            check(label + ' exit', p.returncode == expected)
            return p

        def state_tools():
            path = root / 'state' / 'depengine' / 'state.json'
            return json.loads(path.read_text()).get('tools', {}) if path.exists() else {}

        def pipx_calls():
            return pipxlog.read_text().splitlines() if pipxlog.exists() else []

        def inventory():
            p = run('pipx inventory', ['pipx', 'list', '--json'])
            venvs = json.loads(p.stdout or '{}').get('venvs') or {}
            entry = venvs.get(NAME) or {}
            metadata = (entry.get('metadata') or {}).get('main_package') or {}
            return metadata.get('package_version') or ''

        check('pipx version works', run('pipx version', ['pipx', '--version']).returncode == 0)
        check('package initially absent', inventory() == '')
        dep('depengine installs primary', 'install', 'primary')
        check('primary managed', 'primary' in state_tools() and not state_tools()['primary'].get('observed_only'))
        check('managed version installed', inventory() == MANAGED_VERSION)

        why = dep('why alias predicts the shared target', 'why', 'alias')
        check('why reports shared_declared_target', 'shared_declared_target' in why.stdout)
        check('why names the tracked tool', 'primary' in why.stdout)

        before = len(pipx_calls())
        install = dep('install alias is refused', 'install', 'alias', expected=1)
        check('install names the shared target', 'tracked installation(s) primary' in install.stdout)
        check('managed version preserved', inventory() == MANAGED_VERSION)
        check('alias not tracked', 'alias' not in state_tools())
        check('primary state preserved', state_tools().get('primary', {}).get('version') == MANAGED_VERSION)
        refusal_calls = pipx_calls()[before:]
        check('no pipx mutation attempted', not any(call.split()[:1] in (['install'], ['uninstall'], ['upgrade'])
                                                   for call in refusal_calls))
        check('no native commands', not blocklog.exists())

        dep('forget primary metadata only', 'forget', 'primary')
        check('forget keeps the physical package', inventory() == MANAGED_VERSION)
        denied = dep('install alias after forget', 'install', 'alias', expected=1)
        check('untracked replacement still refused', 'replacement requires tracked state' in denied.stdout)
        check('managed version still preserved', inventory() == MANAGED_VERSION)

        removed = run('operator removes the package explicitly', ['pipx', 'uninstall', NAME])
        check('explicit operator removal succeeded', removed.returncode == 0)
        check('package absent after operator removal', inventory() == '')
        dep('install alias on the cleared package', 'install', 'alias')
        check('alias now tracks the newer version', inventory() == OTHER_VERSION)
        check('alias tracked after resolution', 'alias' in state_tools())
    finally:
        server.shutdown()
        server.server_close()
    result = {'scenario': 'real pipx install-side shared declared target', 'pipx': 'real',
              'checks': checks, 'passed': sum(checks.values()), 'total': len(checks),
              'network': 'loopback only', 'host_manager_operations': 0}
    (root / 'observed.json').write_text(json.dumps(result, indent=2, sort_keys=True) + '\n')
    print('RESULT', json.dumps(result, sort_keys=True), flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    main(args.binary, args.out)
