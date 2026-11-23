#!/usr/bin/env python3
"""Verify cross-state removal refusal with a REAL npm, local registry, and private prefix.

Two independent XDG_STATE_HOME roots publish their resources in the per-user
host registry (TMPDIR-isolated here). A removal from one root must be refused
while the other root still tracks the same package.
"""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import threading
from urllib.parse import unquote, urlsplit

NAME = 'depengine-cross-state-030'
VERSION = '1.2.3'


def main(binary: Path, root: Path) -> None:
    binary = binary.resolve(strict=True)
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state-a', 'state-b', 'cache', 'temp',
                 'npm-prefix', 'npm-cache', 'pack', 'package', 'work', 'safe-bin'):
        (root / name).mkdir()
    (root / 'npm-prefix' / 'lib' / 'node_modules').mkdir(parents=True)
    blocklog = root / 'blocked-system.log'
    for cmd in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew', 'choco', 'winget'):
        shim = root / 'safe-bin' / cmd
        shim.write_text('#!/bin/sh\nprintf "blocked\\n" >> "$DEPENGINE_030_BLOCKED"\nexit 86\n')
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
               DEPENGINE_030_BLOCKED=str(blocklog), LC_ALL='C')
    operations, checks = [], {}

    def run(label, argv, *, state_root='a', timeout=65):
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

    package = root / 'package'
    (package / 'package.json').write_text(json.dumps({'name': NAME, 'version': VERSION,
                                                       'bin': {NAME: 'cli.js'}}))
    (package / 'cli.js').write_text('#!/usr/bin/env node\nconsole.log("cross-state-024");\n')
    (package / 'cli.js').chmod(0o755)
    packed = run('npm pack local package', ['npm', 'pack', package, '--json',
                                            '--ignore-scripts', '--pack-destination', root / 'pack'])
    check('npm pack succeeded', packed.returncode == 0)
    # npm >= 11 returns a name-keyed object for `pack --json`; older
    # releases return a one-element array.
    metadata = json.loads(packed.stdout)
    entry = metadata[NAME] if isinstance(metadata, dict) else metadata[0]
    tarball = root / 'pack' / entry['filename']
    tarbytes = tarball.read_bytes()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            resource = unquote(urlsplit(self.path).path).lstrip('/')
            base = f'http://127.0.0.1:{self.server.server_port}'
            if resource in (NAME, NAME + '/latest'):
                content = json.dumps({'name': NAME, 'dist-tags': {'latest': VERSION},
                                      'versions': {VERSION: {'name': NAME, 'version': VERSION,
                                                  'bin': {NAME: 'cli.js'},
                                                  'dist': {'tarball': f'{base}/{NAME}/-/{tarball.name}',
                                                           'shasum': hashlib.sha1(tarbytes).hexdigest()}}}}).encode()
                content_type = 'application/json'
            elif resource == f'{NAME}/-/{tarball.name}':
                content, content_type = tarbytes, 'application/octet-stream'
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
        for rootid, logical in (('a', 'primary'), ('b', 'alias')):
            (root / 'work' / f'schema-{rootid}.toml').write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.{logical}]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{VERSION}", registry = "{base}" }}
''')

        def dep(label, action, tool, *, state_root, schema_id=None, expected=0, extra=()):
            args = [str(binary), action]
            if action in ('remove', 'forget', 'why', 'status'):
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
        dep('state A installs primary', 'install', 'primary', state_root='a')
        check('A managed physical package', 'primary' in state_tools('a') and
              not state_tools('a')['primary'].get('observed_only') and
              inventory().get(NAME, {}).get('version') == VERSION)
        dep('state B observes alias', 'install', 'alias', state_root='b')
        check('B observed-only state', state_tools('b').get('alias', {}).get('observed_only') is True)
        check('A cannot see alias in its state', 'alias' not in state_tools('a'))
        check('B cannot see primary in its state', 'primary' not in state_tools('b'))
        dep('state A dry-run refuses while B tracks the package', 'remove', 'primary',
            state_root='a', extra=('--dry-run',), expected=1)
        check('dry-run preserved npm package', NAME in inventory())
        dep('state A removal refuses while B tracks the package', 'remove', 'primary',
            state_root='a', expected=1)
        check('refused removal preserved npm package', NAME in inventory())
        check('A state retained', 'primary' in state_tools('a'))
        check('B still tracks external alias', state_tools('b').get('alias', {}).get('observed_only') is True)
        dep('B explicitly forgets alias', 'forget', 'alias', state_root='b')
        check('B metadata cleared', 'alias' not in state_tools('b'))
        dep('state A removes after B released the package', 'remove', 'primary', state_root='a')
        check('physical package absent after A removal', NAME not in inventory())
        check('A state cleared', 'primary' not in state_tools('a'))

        # Control: two distinct schema files in the SAME XDG_STATE_HOME.
        # Delivery 023 refuses through the shared state; the host registry is
        # not needed for this case.
        # The 023 guard can see both tracked entries and must reject removal.
        dep('shared-root installs from schema A', 'install', 'primary', state_root='a')
        check('shared-root npm package present', inventory().get(NAME, {}).get('version') == VERSION)
        dep('shared-root observes from schema B', 'install', 'alias',
            state_root='a', schema_id='b')
        check('shared-root tracks both entries', set(state_tools('a')) == {'primary', 'alias'} and
              state_tools('a')['alias'].get('observed_only') is True)
        dep('shared-root rejects dry-run', 'remove', 'primary', state_root='a',
            extra=('--dry-run',), expected=1)
        dep('shared-root rejects removal', 'remove', 'primary', state_root='a', expected=1)
        check('shared-root retains package and records', NAME in inventory() and
              set(state_tools('a')) == {'primary', 'alias'})
        dep('shared-root forgets alias', 'forget', 'alias', state_root='a')
        dep('shared-root removes after explicit forget', 'remove', 'primary', state_root='a')
        check('control cleanup completed', NAME not in inventory() and not state_tools('a'))
        check('no native-manager shims called', not blocklog.exists())
    finally:
        server.shutdown()
        server.server_close()

    result = {'scenario': 'independent state roots share one physical npm prefix',
              'npm': 'real', 'hazard': 'A removes package B still tracks',
              'cross_state_ownership_safe': True,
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
