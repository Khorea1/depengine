#!/usr/bin/env python3
"""Real npm probe: install must not replace a package another tool tracks.

Fully isolated: the probe creates its own HOME, XDG roots, npm prefix/cache and
a loopback registry. Only the two disposable package versions are installed.
"""
import argparse
import hashlib
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import subprocess
import threading
from urllib.parse import unquote, urlsplit

NAME = 'depengine-shared-target-025'
MANAGED_VERSION = '1.2.3'
OTHER_VERSION = '2.0.0'


def main(binary, root):
    binary = binary.resolve(strict=True)
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state', 'cache', 'temp', 'npm-prefix', 'npm-cache', 'safe-bin', 'work'):
        (root / name).mkdir()
    (root / 'npm-prefix' / 'lib' / 'node_modules').mkdir(parents=True)
    blocklog = root / 'blocked-system.log'
    for cmd in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew', 'choco', 'winget'):
        shim = root / 'safe-bin' / cmd
        shim.write_text('#!/bin/sh\nprintf "blocked\\n" >> "$DEPENGINE_025_BLOCKED"\nexit 86\n')
        shim.chmod(0o755)
    env = dict(os.environ,
               HOME=str(root / 'home'), XDG_CONFIG_HOME=str(root / 'config'),
               XDG_STATE_HOME=str(root / 'state'), XDG_CACHE_HOME=str(root / 'cache'),
               TMPDIR=str(root / 'temp'),
               PATH=str(root / 'safe-bin') + os.pathsep + os.environ['PATH'],
               npm_config_prefix=str(root / 'npm-prefix'), npm_config_cache=str(root / 'npm-cache'),
               npm_config_audit='false', npm_config_fund='false',
               npm_config_update_notifier='false', npm_config_loglevel='error',
               npm_config_fetch_retries='0', npm_config_fetch_timeout='5000',
               DEPENGINE_025_BLOCKED=str(blocklog), LC_ALL='C')
    operations, checks = [], {}

    def run(label, argv, timeout=70):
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

    def pack(version):
        package = root / ('package-' + version)
        package.mkdir()
        (package / 'package.json').write_text(json.dumps({
            'name': NAME, 'version': version,
            'bin': {NAME: 'cli.js'},
        }))
        (package / 'cli.js').write_text(f'#!/usr/bin/env node\nconsole.log("{version}");\n')
        (package / 'cli.js').chmod(0o755)
        packed = run('npm pack ' + version, ['npm', 'pack', package, '--json',
                                            '--ignore-scripts', '--pack-destination', root / ('pack-' + version)])
        if packed.returncode != 0:
            raise AssertionError(packed.stderr)
        metadata = json.loads(packed.stdout)
        entry = metadata[NAME] if isinstance(metadata, dict) else metadata[0]
        tarball = root / ('pack-' + version) / entry['filename']
        return tarball, tarball.read_bytes()

    (root / ('pack-' + MANAGED_VERSION)).mkdir()
    (root / ('pack-' + OTHER_VERSION)).mkdir()
    tarball1, bytes1 = pack(MANAGED_VERSION)
    tarball2, bytes2 = pack(OTHER_VERSION)

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            resource = unquote(urlsplit(self.path).path).lstrip('/')
            base = f'http://127.0.0.1:{self.server.server_port}'
            if resource in (NAME, NAME + '/latest'):
                content = json.dumps({
                    'name': NAME,
                    'dist-tags': {'latest': OTHER_VERSION},
                    'versions': {
                        MANAGED_VERSION: {'name': NAME, 'version': MANAGED_VERSION,
                                          'bin': {NAME: 'cli.js'},
                                          'dist': {'tarball': f'{base}/{NAME}/-/{tarball1.name}',
                                                   'shasum': hashlib.sha1(bytes1).hexdigest()}},
                        OTHER_VERSION: {'name': NAME, 'version': OTHER_VERSION,
                                        'bin': {NAME: 'cli.js'},
                                        'dist': {'tarball': f'{base}/{NAME}/-/{tarball2.name}',
                                                 'shasum': hashlib.sha1(bytes2).hexdigest()}},
                    },
                }).encode()
                content_type = 'application/json'
            elif resource == f'{NAME}/-/{tarball1.name}':
                content, content_type = bytes1, 'application/octet-stream'
            elif resource == f'{NAME}/-/{tarball2.name}':
                content, content_type = bytes2, 'application/octet-stream'
            else:
                self.send_response(404)
                self.end_headers()
                return
            self.send_response(200)
            self.send_header('Content-Type', content_type)
            self.send_header('Content-Length', str(len(content)))
            self.end_headers()
            self.wfile.write(content)

    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        base = f'http://127.0.0.1:{server.server_port}'
        env['npm_config_registry'] = base
        schema = root / 'work' / 'schema.toml'
        schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.primary]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{MANAGED_VERSION}", registry = "{base}" }}
[tools.alias]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{OTHER_VERSION}", registry = "{base}" }}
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

        def inventory():
            p = run('npm inventory', ['npm', 'ls', '-g', '--depth=0', '--json'])
            return json.loads(p.stdout or '{}').get('dependencies', {})

        check('npm version works', run('npm version', ['npm', '--version']).returncode == 0)
        check('package initially absent', NAME not in inventory())
        dep('depengine installs primary', 'install', 'primary')
        check('primary managed', 'primary' in state_tools() and not state_tools()['primary'].get('observed_only'))
        check('managed version installed', inventory().get(NAME, {}).get('version') == MANAGED_VERSION)
        why = dep('why alias predicts the shared target', 'why', 'alias')
        check('why reports shared_declared_target', 'shared_declared_target' in why.stdout)
        check('why names the tracked tool', 'primary' in why.stdout)

        install = dep('install alias is refused', 'install', 'alias', expected=1)
        check('install names the shared target', 'tracked installation(s) primary' in install.stdout)
        check('managed version preserved', inventory().get(NAME, {}).get('version') == MANAGED_VERSION)
        check('alias not tracked', 'alias' not in state_tools())
        check('primary state preserved', state_tools().get('primary', {}).get('version') == MANAGED_VERSION)

        sideeffect = root / 'npm-prefix' / 'lib' / 'node_modules' / NAME
        check('no stray second install', sideeffect.is_dir())
        check('no native commands', not blocklog.exists())

        # Explicit resolution: dropping primary's tracking removes the guard.
        dep('forget primary metadata only', 'forget', 'primary')
        check('forget keeps the physical package', inventory().get(NAME, {}).get('version') == MANAGED_VERSION)
        # Dropping the tracking record does not authorize an untracked replacement.
        denied = dep('install alias after forget', 'install', 'alias', expected=1)
        check('untracked replacement still refused', 'replacement requires tracked state' in denied.stdout)
        check('managed version still preserved', inventory().get(NAME, {}).get('version') == MANAGED_VERSION)
        # The operator must remove the physical package explicitly, then install.
        removed = run('operator removes the package explicitly', ['npm', 'uninstall', '-g', NAME])
        check('explicit operator removal succeeded', removed.returncode == 0)
        check('package absent after operator removal', NAME not in inventory())
        dep('install alias on the cleared package', 'install', 'alias')
        check('alias now tracks the newer version', inventory().get(NAME, {}).get('version') == OTHER_VERSION)
        check('alias tracked after resolution', 'alias' in state_tools())
    finally:
        server.shutdown()
        server.server_close()
    result = {'scenario': 'real npm install-side shared declared target', 'npm': 'real',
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
