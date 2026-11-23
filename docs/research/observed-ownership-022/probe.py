#!/usr/bin/env python3
"""Real npm preexisting-install ownership probe, fully isolated and offline except loopback."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import threading
from urllib.parse import unquote, urlsplit

NAME = 'depengine-external-022'
VERSION = '1.2.3'


def main(binary, root):
    binary = binary.resolve(strict=True)
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state', 'cache', 'temp', 'npm-prefix', 'npm-cache', 'pack', 'package', 'work', 'safe-bin'):
        (root / name).mkdir()
    blocklog = root / 'blocked-system.log'
    for cmd in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew', 'choco', 'winget'):
        shim = root / 'safe-bin' / cmd
        shim.write_text('#!/bin/sh\nprintf "blocked\\n" >> "$DEPENGINE_022_BLOCKED"\nexit 86\n')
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
               DEPENGINE_022_BLOCKED=str(blocklog), LC_ALL='C')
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

    package = root / 'package'
    (package / 'package.json').write_text(json.dumps({'name': NAME, 'version': VERSION,
                                                       'bin': {'depengine-external-022': 'cli.js'}}))
    (package / 'cli.js').write_text('#!/usr/bin/env node\nconsole.log("external-022");\n')
    (package / 'cli.js').chmod(0o755)
    packed = run('npm pack local package', ['npm', 'pack', package, '--json', '--ignore-scripts', '--pack-destination', root / 'pack'])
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
                                                  'bin': {'depengine-external-022': 'cli.js'},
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
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        base = f'http://127.0.0.1:{server.server_port}'
        env['npm_config_registry'] = base
        schema = root / 'work' / 'schema.toml'
        schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.probe]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{VERSION}", registry = "{base}" }}
''')

        def dep(label, action, expected=0, extra=()):
            args = [str(binary), action]
            if action in ('remove', 'forget', 'why'):
                args.append('probe')
            args += ['--json']
            if action not in ('forget',):
                args += ['--schema', str(schema)]
            if action in ('install', 'why', 'status', 'audit'):
                args += ['--no-manifest', '--no-catalog'] if action != 'audit' else ['--no-manifest']
            args += list(extra)
            p = run(label, args)
            check(label + ' exit', p.returncode == expected)
            return p

        def state_tool():
            path = root / 'state' / 'depengine' / 'state.json'
            return json.loads(path.read_text()).get('tools', {}).get('probe') if path.exists() else None

        def inventory():
            p = run('npm inventory', ['npm', 'ls', '-g', '--depth=0', '--json'])
            return json.loads(p.stdout or '{}').get('dependencies', {})

        check('npm version works', run('npm version', ['npm', '--version']).returncode == 0)
        check('external package initially absent', NAME not in inventory())
        check('external npm install succeeded', run('external npm install', ['npm', 'install', '-g', f'{NAME}@{VERSION}', '--ignore-scripts']).returncode == 0)
        check('external package physically present', inventory().get(NAME, {}).get('version') == VERSION)
        dep('depengine observes existing package', 'install')
        check('persisted observed_only is true', state_tool() is not None and state_tool().get('observed_only') is True)
        check('no owned resources were claimed', not json.loads((root/'state'/'depengine'/'state.json').read_text()).get('owned_resources'))
        status = dep('status distinguishes external origin', 'status')
        check('status shows external observation', '"status": "observed"' in status.stdout and '"observed_only": true' in status.stdout)
        audit = dep('audit reports ownership warning', 'audit')
        check('audit identifies external observation', 'W_TOOL_EXTERNAL_OBSERVED' in audit.stdout)
        dep('remove dry-run rejected', 'remove', 1, ('--dry-run',))
        dep('remove rejected', 'remove', 1)
        check('external package remains installed', inventory().get(NAME, {}).get('version') == VERSION)
        check('external provenance survived remove', state_tool() is not None and state_tool().get('observed_only') is True)
        dep('forget observation', 'forget')
        check('forget clears metadata only', state_tool() is None and NAME in inventory())
        dep('reobserve cannot adopt', 'install')
        check('external package still marked observed', state_tool() is not None and state_tool().get('observed_only') is True)
        check('external npm uninstall succeeded', run('external npm uninstall', ['npm', 'uninstall', '-g', NAME]).returncode == 0)
        check('external package absent', NAME not in inventory())
        dep('clear stale observation', 'forget')
        dep('depengine installs clean package', 'install')
        check('managed package has no external provenance', state_tool() is not None and not state_tool().get('observed_only'))
        check('managed package installed', inventory().get(NAME, {}).get('version') == VERSION)
        dep('depengine removes managed package', 'remove')
        check('managed package removed', NAME not in inventory())
        check('managed state removed', state_tool() is None)
        check('no native system manager invoked', not blocklog.exists())
    finally:
        server.shutdown()
        server.server_close()
    result = {'scenario': 'real npm preexisting package ownership', 'npm': 'real',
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
