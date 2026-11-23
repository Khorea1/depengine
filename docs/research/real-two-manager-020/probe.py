#!/usr/bin/env python3
"""Offline real npm + pipx lifecycle probe; every mutation uses disposable prefixes.

The wheel and npm tarball are built locally. A loopback server acts as both
registries. No package index or host OS package mutation is required.
"""
import argparse
import csv
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote, urlsplit
import zipfile

NPM_NAME = 'depengine-dual-npm-020'
PIPX_NAME = 'depengine-dual-pipx-020'
VERSION = '1.2.3'


def run(argv, env, cwd, timeout=75):
    try:
        p = subprocess.run([str(x) for x in argv], cwd=cwd, env=env,
                           capture_output=True, text=True, timeout=timeout, check=False)
        return {'argv': [str(x) for x in argv], 'exit': p.returncode,
                'stdout': p.stdout[-9000:], 'stderr': p.stderr[-9000:]}
    except subprocess.TimeoutExpired as exc:
        raise RuntimeError(f'timed out after {timeout}s: {argv}') from exc


def create_wheel(target):
    wheel_name = PIPX_NAME.replace('-', '_')
    dist_name = f'{wheel_name}-{VERSION}.dist-info'
    filename = f'{wheel_name}-{VERSION}-py3-none-any.whl'
    payloads = {
        'depengine_020/__init__.py': b'',
        'depengine_020/cli.py': b'def main():\n    print("depengine pipx 020 " + "1.2.3")\n',
        f'{dist_name}/METADATA': (f'Metadata-Version: 2.1\nName: {PIPX_NAME}\nVersion: {VERSION}\nSummary: Isolated test executable\n\n').encode(),
        f'{dist_name}/WHEEL': b'Wheel-Version: 1.0\nGenerator: depengine-probe-020\nRoot-Is-Purelib: true\nTag: py3-none-any\n',
        f'{dist_name}/entry_points.txt': b'[console_scripts]\ndepengine-pipx-020 = depengine_020.cli:main\n',
    }
    rows = []
    for name, content in payloads.items():
        digest = hashlib.sha256(content).digest()
        import base64
        checksum = base64.urlsafe_b64encode(digest).decode().rstrip('=')
        rows.append((name, 'sha256=' + checksum, str(len(content))))
    record = f'{dist_name}/RECORD'
    rows.append((record, '', ''))
    output = io.StringIO()
    writer = csv.writer(output, lineterminator='\n')
    writer.writerows(rows)
    payloads[record] = output.getvalue().encode()
    with zipfile.ZipFile(target / filename, 'w', compression=zipfile.ZIP_DEFLATED) as whl:
        for name, content in payloads.items():
            whl.writestr(name, content)
    return filename


def main(binary, out):
    binary = binary.resolve(strict=True)
    out.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state', 'cache', 'temp', 'npm-prefix', 'npm-cache',
                 'pipx-home', 'pipx-bin', 'work', 'wheelhouse', 'npm-package', 'npm-tar', 'safe-bin'):
        (out / name).mkdir()
    (out / 'npm-prefix' / 'lib' / 'node_modules').mkdir(parents=True)
    blocked_file = out / 'blocked-native.log'
    for name in ('apt-get', 'apt', 'dpkg', 'sudo', 'pacman', 'dnf', 'yum', 'brew'):
        path = out / 'safe-bin' / name
        path.write_text('#!/bin/sh\nprintf "%s %s\\n" "$0" "$*" >> "$DEPENGINE_020_BLOCKED"\nexit 86\n')
        path.chmod(0o755)

    env = dict(os.environ,
               HOME=str(out/'home'), XDG_CONFIG_HOME=str(out/'config'),
               XDG_STATE_HOME=str(out/'state'), XDG_CACHE_HOME=str(out/'cache'),
               TMPDIR=str(out/'temp'),
               PATH=str(out/'safe-bin') + os.pathsep + os.environ['PATH'],
               LC_ALL='C', DEPENGINE_020_BLOCKED=str(blocked_file),
               npm_config_prefix=str(out/'npm-prefix'), npm_config_cache=str(out/'npm-cache'),
               npm_config_audit='false', npm_config_fund='false',
               npm_config_update_notifier='false', npm_config_loglevel='error',
               npm_config_fetch_retries='0', npm_config_fetch_timeout='5000',
               PIPX_HOME=str(out/'pipx-home'), PIPX_BIN_DIR=str(out/'pipx-bin'),
               PIPX_DEFAULT_PYTHON=sys.executable,
               PIP_DISABLE_PIP_VERSION_CHECK='1', PIP_NO_INPUT='1',
               PIP_DEFAULT_TIMEOUT='7')
    npm_package = out/'npm-package'
    (npm_package/'package.json').write_text(json.dumps({
        'name': NPM_NAME, 'version': VERSION,
        'bin': {'depengine-npm-020': 'cli.js'}}))
    (npm_package/'cli.js').write_text('#!/usr/bin/env node\nconsole.log("depengine npm 020 1.2.3");\n')
    (npm_package/'cli.js').chmod(0o755)
    packed = run(['npm', 'pack', npm_package, '--json', '--ignore-scripts',
                  '--pack-destination', out/'npm-tar'], env, out/'work')
    if packed['exit']:
        raise RuntimeError('npm pack: ' + json.dumps(packed))
    tarfile = out/'npm-tar'/json.loads(packed['stdout'])[0]['filename']
    npm_tarball = tarfile.read_bytes()
    wheel_file = create_wheel(out/'wheelhouse')
    wheel_bytes = (out/'wheelhouse'/wheel_file).read_bytes()
    # Debian's pipx upgrades its shared pip library even with an isolated index.
    # Serve the system-provided pip wheel over loopback; never contact PyPI.
    pip_wheels = sorted(Path('/usr/share/python-wheels').glob('pip-*.whl'))
    if not pip_wheels:
        raise RuntimeError('offline pip wheel unavailable under /usr/share/python-wheels')
    pip_wheel = pip_wheels[-1]
    pip_wheel_bytes = pip_wheel.read_bytes()
    observed_requests = []

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            return
        def do_GET(self):
            resource = unquote(urlsplit(self.path).path).lstrip('/')
            observed_requests.append(resource)
            base = f'http://127.0.0.1:{self.server.server_port}'
            if resource in (NPM_NAME, NPM_NAME + '/latest'):
                data = json.dumps({'name': NPM_NAME, 'dist-tags': {'latest': VERSION},
                                   'versions': {VERSION: {'name': NPM_NAME, 'version': VERSION,
                                    'bin': {'depengine-npm-020': 'cli.js'},
                                    'dist': {'tarball': f'{base}/{NPM_NAME}/-/{tarfile.name}',
                                             'shasum': hashlib.sha1(npm_tarball).hexdigest()}}}}).encode()
                mime = 'application/json'
            elif resource == f'{NPM_NAME}/-/{tarfile.name}':
                data, mime = npm_tarball, 'application/octet-stream'
            elif resource == f'simple/{PIPX_NAME}/':
                data = f'<html><body><a href="{base}/wheelhouse/{wheel_file}">{wheel_file}</a></body></html>'.encode()
                mime = 'text/html'
            elif resource == f'wheelhouse/{wheel_file}':
                data, mime = wheel_bytes, 'application/octet-stream'
            elif resource == 'simple/pip/':
                data = f'<html><body><a href="{base}/wheelhouse/{pip_wheel.name}">{pip_wheel.name}</a></body></html>'.encode()
                mime = 'text/html'
            elif resource == f'wheelhouse/{pip_wheel.name}':
                data, mime = pip_wheel_bytes, 'application/octet-stream'
            else:
                self.send_response(404)
                self.end_headers()
                return
            self.send_response(200)
            self.send_header('Content-Type', mime)
            self.send_header('Content-Length', str(len(data)))
            self.end_headers()
            self.wfile.write(data)

    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    commands = []
    checks = {}
    try:
        base = f'http://127.0.0.1:{server.server_port}'
        env['npm_config_registry'] = base
        env['PIP_INDEX_URL'] = base + '/simple/'
        # Every pip invocation is forced to the loopback index; no external services.
        schema = out/'work'/'schema.toml'
        def schema_for(order, allowed):
            schema.write_text(f'''schema_version = 1
[defaults]
method_order = {json.dumps(order)}
[tools.probe]
method_only = {json.dumps(allowed)}
npm = {{ pkg = "{NPM_NAME}", version = "{VERSION}", registry = "{base}" }}
pipx = {{ pkg = "{PIPX_NAME}", version = "{VERSION}", index_url = "{base}/simple/" }}
''')
        def command(name, argv, timeout=75):
            result = run(argv, env, out/'work', timeout=timeout)
            commands.append({'name': name, **result})
            return result
        def check(name, test, detail=''):
            checks[name] = bool(test)
            print(f'CHECK {name}: {bool(test)} {detail}', flush=True)
            if not test:
                raise AssertionError(name + ' ' + detail + '\n' + json.dumps(commands[-2:], indent=2)[-6000:])
        def dep(name, action, expected_exit=0):
            args = [str(binary), action]
            if action in ('why', 'remove'):
                args.append('probe')
            args += ['--schema', str(schema)]
            if action != 'remove':
                args += ['--no-catalog', '--no-manifest']
            args += ['--json']
            result = command(name, args)
            check(name + ' exit', result['exit'] == expected_exit, f'exit={result["exit"]}')
            return result
        def tracked_method():
            location = out/'state'/'depengine'/'state.json'
            if not location.exists():
                return None
            return json.loads(location.read_text()).get('tools', {}).get('probe', {}).get('method')
        def npm_inventory():
            result = command('npm list', ['npm', 'ls', '-g', '--depth=0', '--json'])
            return json.loads(result['stdout']).get('dependencies', {})
        def pipx_inventory():
            result = command('pipx list', ['pipx', 'list', '--json'])
            if result['exit']:
                raise RuntimeError('pipx inventory error: '+json.dumps(result))
            return json.loads(result['stdout']).get('venvs', {})
        check('npm version', command('npm --version', ['npm', '--version'])['exit'] == 0)
        check('pipx version', command('pipx --version', ['pipx', '--version'])['exit'] == 0)
        check('initial npm absent', NPM_NAME not in npm_inventory())
        check('initial pipx absent', PIPX_NAME not in pipx_inventory())
        # npm -> changed preference -> stop instead of duplicating in pipx.
        schema_for(['npm','pipx'], ['npm','pipx'])
        dep('npm installation via depengine', 'install')
        check('npm installed exact version', npm_inventory().get(NPM_NAME,{}).get('version') == VERSION)
        check('tracked method is npm', tracked_method() == 'npm')
        npm_bin = out/'npm-prefix'/'bin'/'depengine-npm-020'
        npm_cli = command('npm console script', [npm_bin]) if npm_bin.exists() else {'exit': 127, 'stdout': ''}
        check('npm CLI executable works', npm_cli['exit'] == 0 and '1.2.3' in npm_cli['stdout'])
        check('pipx not installed during npm selection', PIPX_NAME not in pipx_inventory())
        npm_status = dep('npm managed status', 'status')
        check('npm status reports owned method/version',
              '"method": "npm"' in npm_status['stdout'] and '"state": "satisfied"' in npm_status['stdout'])
        schema_for(['pipx','npm'], ['pipx','npm'])
        why = dep('npm to pipx why', 'why')
        check('npm to pipx conflict explained', 'tracked_method_conflict' in why['stdout'])
        conflict = dep('npm to pipx blocked', 'install', expected_exit=1)
        check('npm to pipx conflict diagnosed', 'tracked_method_conflict' in conflict['stdout'] or 'tracked' in conflict['stdout'].lower())
        check('npm still installed after blocked switch', npm_inventory().get(NPM_NAME,{}).get('version') == VERSION)
        check('pipx still absent after blocked switch', PIPX_NAME not in pipx_inventory())
        check('blocked switch preserved npm ownership', tracked_method() == 'npm')
        schema_for(['npm'], ['npm'])
        dep('npm remove by tracked manager', 'remove')
        check('npm removed', NPM_NAME not in npm_inventory())
        check('npm state cleared after removal', tracked_method() is None)
        # Actual pipx installation, observation, preference conflict, and removal.
        schema_for(['pipx','npm'], ['pipx','npm'])
        dep('pipx installation via depengine', 'install')
        check('pipx installed exact version', pipx_inventory().get(PIPX_NAME,{}).get('metadata',{}).get('main_package',{}).get('package_version') == VERSION)
        check('tracked method is pipx', tracked_method() == 'pipx')
        pipx_bin = out/'pipx-bin'/'depengine-pipx-020'
        pipx_cli = command('pipx console script', [pipx_bin]) if pipx_bin.exists() else {'exit': 127, 'stdout': ''}
        check('pipx CLI executable works', pipx_cli['exit'] == 0 and '1.2.3' in pipx_cli['stdout'])
        check('npm not installed during pipx selection', NPM_NAME not in npm_inventory())
        pipx_status = dep('pipx managed status', 'status')
        check('pipx status reports owned method/version',
              '"method": "pipx"' in pipx_status['stdout'] and '"state": "satisfied"' in pipx_status['stdout'])
        schema_for(['npm','pipx'], ['npm','pipx'])
        why2 = dep('pipx to npm why', 'why')
        check('pipx to npm conflict explained', 'tracked_method_conflict' in why2['stdout'])
        conflict2 = dep('pipx to npm blocked', 'install', expected_exit=1)
        check('pipx to npm conflict diagnosed', 'tracked_method_conflict' in conflict2['stdout'] or 'tracked' in conflict2['stdout'].lower())
        check('pipx still installed after blocked switch', pipx_inventory().get(PIPX_NAME,{}).get('metadata',{}).get('main_package',{}).get('package_version') == VERSION)
        check('npm still absent after blocked switch', NPM_NAME not in npm_inventory())
        check('blocked switch preserved pipx ownership', tracked_method() == 'pipx')
        schema_for(['pipx'], ['pipx'])
        dep('pipx remove by tracked manager', 'remove')
        check('pipx removed', PIPX_NAME not in pipx_inventory())
        check('pipx state cleared after removal', tracked_method() is None)
        check('npm final absent', NPM_NAME not in npm_inventory())
        check('no host-native manager invoked', not blocked_file.exists())
        check('pipx bootstrap obtained pip from loopback', 'simple/pip/' in observed_requests)
        result = {'runtime': {'npm': commands[0]['stdout'].strip(), 'pipx': commands[1]['stdout'].strip()},
                  'checks': checks, 'summary': {'passed': sum(checks.values()), 'total': len(checks)},
                  'registry_routes': sorted(set(observed_requests))}
        (out/'observed.json').write_text(json.dumps(result, indent=2, sort_keys=True) + '\n')
        (out/'commands.json').write_text(json.dumps(commands, indent=2) + '\n')
        print(json.dumps(result['summary'], sort_keys=True))
    finally:
        server.shutdown()
        server.server_close()


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('binary', type=Path)
    parser.add_argument('output_directory', type=Path)
    a = parser.parse_args()
    main(a.binary, a.output_directory)
