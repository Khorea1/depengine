#!/usr/bin/env python3
"""Verify cross-state install refusal with real npm, a local registry and two versions.

Root B owns version 1.2.3. Root A wants 2.0.0: depengine must refuse to replace
the package B still tracks, leave npm at 1.2.3, and record nothing in A. Equal
pins are compatible, and a removal still waits for B's explicit release.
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

NAME = 'depengine-cross-state-031'
OLD = '1.2.3'
NEW = '2.0.0'


def main(binary: Path, root: Path) -> None:
    binary = binary.resolve(strict=True)
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state-a', 'state-b', 'cache', 'temp',
                 'npm-prefix', 'npm-cache', 'pack', 'work', 'safe-bin'):
        (root / name).mkdir()
    (root / 'npm-prefix' / 'lib' / 'node_modules').mkdir(parents=True)
    blocklog = root / 'blocked-system.log'
    for cmd in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew', 'choco', 'winget'):
        shim = root / 'safe-bin' / cmd
        shim.write_text('#!/bin/sh\nprintf "blocked\\n" >> "$DEPENGINE_031_BLOCKED"\nexit 86\n')
        shim.chmod(0o755)
    env = dict(os.environ,
               HOME=str(root / 'home'), XDG_CONFIG_HOME=str(root / 'config'),
               XDG_STATE_HOME=str(root / 'state-a'), XDG_CACHE_HOME=str(root / 'cache'),
               TMPDIR=str(root / 'temp'),
               PATH=str(root / 'safe-bin') + os.pathsep + os.environ['PATH'],
               npm_config_prefix=str(root / 'npm-prefix'), npm_config_cache=str(root / 'npm-cache'),
               npm_config_audit='false', npm_config_fund='false',
               npm_config_update_notifier='false', npm_config_loglevel='error',
               npm_config_fetch_retries='0', npm_config_fetch_timeout='5000',
               DEPENGINE_031_BLOCKED=str(blocklog), LC_ALL='C')
    operations, checks = [], {}

    def run(label, argv, *, state_root='a', timeout=75):
        runenv = env | {'XDG_STATE_HOME': str(root / ('state-' + state_root))}
        p = subprocess.run([str(a) for a in argv], env=runenv, cwd=root / 'work',
                           capture_output=True, text=True, timeout=timeout, check=False)
        operations.append({'name': label, 'exit': p.returncode,
                           'stdout': p.stdout[-4000:], 'stderr': p.stderr[-4000:]})
        return p

    def check(label, condition):
        checks[label] = bool(condition)
        print('CHECK', label, bool(condition), flush=True)
        if not condition:
            raise AssertionError(f'{label}: {json.dumps(operations[-3:], indent=2)}')

    tarballs, shasums = {}, {}
    for version in (OLD, NEW):
        package = root / f'package-{version}'
        package.mkdir()
        (package / 'package.json').write_text(json.dumps({'name': NAME, 'version': version,
                                                          'bin': {NAME: 'cli.js'}}))
        (package / 'cli.js').write_text(f'#!/usr/bin/env node\nconsole.log("{NAME} {version}");\n')
        (package / 'cli.js').chmod(0o755)
        packed = run(f'npm pack {version}', ['npm', 'pack', package, '--json',
                                             '--ignore-scripts', '--pack-destination', root / 'pack'])
        check(f'npm pack {version} succeeded', packed.returncode == 0)
        metadata = json.loads(packed.stdout)
        entry = metadata[NAME] if isinstance(metadata, dict) else metadata[0]
        tarball = root / 'pack' / entry['filename']
        tarballs[version] = tarball.read_bytes()
        shasums[version] = hashlib.sha1(tarballs[version]).hexdigest()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            resource = unquote(urlsplit(self.path).path).lstrip('/')
            base = f'http://127.0.0.1:{self.server.server_port}'
            versions = {v: {'name': NAME, 'version': v, 'bin': {NAME: 'cli.js'},
                            'dist': {'tarball': f'{base}/{NAME}/-/{NAME}-{v}.tgz',
                                     'shasum': shasums[v]}} for v in (OLD, NEW)}
            if resource in (NAME, NAME + '/latest'):
                content = json.dumps({'name': NAME, 'dist-tags': {'latest': NEW},
                                      'versions': versions}).encode()
                content_type = 'application/json'
            elif resource in (f'{NAME}/-/{NAME}-{OLD}.tgz', f'{NAME}/-/{NAME}-{NEW}.tgz'):
                version = OLD if OLD in resource else NEW
                content, content_type = tarballs[version], 'application/octet-stream'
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
        for rootid, version in (('a', NEW), ('b', OLD)):
            (root / 'work' / f'schema-{rootid}.toml').write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.tool-{rootid}]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{version}", registry = "{base}" }}
''')

        def dep(label, action, tool, *, state_root, schema_id=None, expected=0, extra=()):
            args = [str(binary), action]
            if action in ('remove', 'forget'):
                args.append(tool)
            args += ['--json']
            if action != 'forget':
                args += ['--schema', str(root / 'work' / f'schema-{schema_id or state_root}.toml')]
            if action in ('install', 'why', 'status', 'audit'):
                args += ['--no-manifest']
                if action != 'audit':
                    args += ['--no-catalog']
            if action == 'install':
                args += ['--only', tool]
            args += list(extra)
            p = run(label, args, state_root=state_root)
            check(label + ' exit', p.returncode == expected)
            return p

        def state_tools(rootid):
            path = root / ('state-' + rootid) / 'depengine' / 'state.json'
            return json.loads(path.read_text()).get('tools', {}) if path.exists() else {}

        def inventory():
            p = run('npm inventory', ['npm', 'ls', '-g', '--depth=0', '--json'])
            check('npm inventory command valid', p.returncode == 0)
            return json.loads(p.stdout or '{}').get('dependencies', {})

        check('npm executable works', run('npm version', ['npm', '--version']).returncode == 0)
        check('package initially absent', NAME not in inventory())

        dep('B installs 1.2.3', 'install', 'tool-b', state_root='b')
        check('B owns version 1.2.3', state_tools('b').get('tool-b', {}).get('version') == OLD and
              inventory().get(NAME, {}).get('version') == OLD)

        dep('A dry-run refuses 2.0.0 replacement', 'install', 'tool-a', state_root='a',
            extra=('--dry-run',), expected=1)
        check('dry-run kept npm at 1.2.3', inventory().get(NAME, {}).get('version') == OLD)
        dep('A install refuses 2.0.0 replacement', 'install', 'tool-a', state_root='a', expected=1)
        check('refused install kept npm at 1.2.3', inventory().get(NAME, {}).get('version') == OLD)
        check('A recorded nothing', 'tool-a' not in state_tools('a'))

        # Equal pins are compatible: A observes the already-installed 1.2.3.
        (root / 'work' / 'schema-a.toml').write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.tool-a]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{OLD}", registry = "{base}" }}
''')
        dep('A accepts the equal 1.2.3 pin', 'install', 'tool-a', state_root='a')
        check('A records an external observation', state_tools('a').get('tool-a', {}).get('observed_only') is True)
        check('npm still at 1.2.3', inventory().get(NAME, {}).get('version') == OLD)

        # Removal waits for every live root that still tracks the package.
        dep('B removal refuses while A tracks it', 'remove', 'tool-b', state_root='b', expected=1)
        check('refused removal kept package and B state', NAME in inventory() and 'tool-b' in state_tools('b'))
        dep('A forgets the observation', 'forget', 'tool-a', state_root='a')
        check('A state cleared', 'tool-a' not in state_tools('a'))
        dep('B removes after A released it', 'remove', 'tool-b', state_root='b')
        check('package absent after B removal', NAME not in inventory())
        check('B state cleared', 'tool-b' not in state_tools('b'))
        check('no native-manager shims called', not blocklog.exists())
    finally:
        server.shutdown()
        server.server_close()

    result = {'scenario': 'independent state roots share one physical npm prefix and two versions',
              'npm': 'real', 'hazard': 'A replaces package B tracks at another version',
              'cross_state_install_safe': True,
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
