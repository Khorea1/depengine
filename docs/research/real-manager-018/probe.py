#!/usr/bin/env python3
"""Run real npm CLI through depengine with a loopback registry and isolated prefix."""
import argparse
import hashlib
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
import json
import os
from pathlib import Path
import subprocess
import threading
import signal
import urllib.parse

NAME = 'depengine-lifecycle-probe-018'
VERSIONS = ('1.2.3', '2.0.0')

def command(args, *, env=None, cwd=None, timeout=11):
    proc = subprocess.Popen([str(x) for x in args], env=env, cwd=cwd, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    try: out, err = proc.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        print(f'TIMEOUT pid={proc.pid} args={args}',flush=True)
        proc.send_signal(signal.SIGQUIT)
        try: out, err=proc.communicate(timeout=4)
        except subprocess.TimeoutExpired:
            proc.kill(); out,err=proc.communicate(timeout=3)
        raise RuntimeError(f'command timeout: {args}')
    return {'argv':[str(x) for x in args], 'exit':proc.returncode, 'stdout':out[-7000:], 'stderr':err[-7000:]}

def json_output(output):
    try: return json.loads(output)
    except json.JSONDecodeError:
        start=output.find('{')
        return json.loads(output[start:]) if start >= 0 else None


def run(binary: Path, root: Path):
    root.mkdir(parents=True, exist_ok=False)
    for d in ('home','config','state','cache','npm-prefix','npm-cache','tmp','work','packages','tarballs','pipx-home','pipx-bin','safe-bin'):
        (root/d).mkdir()
    (root/'npm-prefix'/'lib'/'node_modules').mkdir(parents=True)
    # Even on a regressed executor, native package manager operations cannot
    # reach the host. Their invocation is a test failure, not an installation.
    native_guard=root/'blocked-native-commands.log'
    for guard_name in ('apt-get','apt','dpkg','sudo'):
        script=root/'safe-bin'/guard_name
        script.write_text('#!/bin/sh\nprintf "%s %s\\n" "$0" "$*" >> "$DEPENGINE_REAL_018_NATIVE_GUARD"\nexit 86\n')
        script.chmod(0o755)
    log=[]
    pack_env=dict(os.environ, HOME=str(root/'home'), npm_config_cache=str(root/'npm-cache'),
                  npm_config_audit='false', npm_config_fund='false')
    for version in VERSIONS:
        path=root/'packages'/version; path.mkdir()
        (path/'package.json').write_text(json.dumps({'name':NAME,'version':version,'bin':{NAME:'cli.js'}}))
        (path/'cli.js').write_text('#!/usr/bin/env node\nconsole.log('+json.dumps(NAME+' '+version)+');\n')
        (path/'cli.js').chmod(0o755)
        result=command(['npm','pack',str(path),'--pack-destination',str(root/'tarballs'),'--json','--ignore-scripts'],env=pack_env,timeout=60)
        if result['exit']: raise RuntimeError('npm pack failed: '+repr(result))
        filename=json.loads(result['stdout'])[0]['filename']
        (root/'tarballs'/filename).rename(root/'tarballs'/(NAME+'-'+version+'.tgz'))

    events=[]
    class Server(BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def do_GET(self):
            key=urllib.parse.unquote(urllib.parse.urlsplit(self.path).path).lstrip('/')
            events.append(key)
            if key in (NAME, NAME+'/latest'):
                base=f'http://127.0.0.1:{self.server.server_port}'
                manifest={'name':NAME,'dist-tags':{'latest':'2.0.0'},'versions':{}}
                for v in VERSIONS:
                    content=(root/'tarballs'/(NAME+'-'+v+'.tgz')).read_bytes()
                    manifest['versions'][v]={'name':NAME,'version':v,'dist':{
                        'tarball':f'{base}/{NAME}/-/{NAME}-{v}.tgz',
                        'shasum':hashlib.sha1(content).hexdigest()}}
                payload=json.dumps(manifest).encode()
                self.send_response(200); self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(payload)));self.end_headers();self.wfile.write(payload);return
            for v in VERSIONS:
                if key==f'{NAME}/-/{NAME}-{v}.tgz':
                    payload=(root/'tarballs'/(NAME+'-'+v+'.tgz')).read_bytes()
                    self.send_response(200);self.send_header('Content-Type','application/octet-stream');self.send_header('Content-Length',str(len(payload)));self.end_headers();self.wfile.write(payload);return
            self.send_response(404);self.end_headers();self.wfile.write(b'not found')
    registry=ThreadingHTTPServer(('127.0.0.1',0),Server)
    threading.Thread(target=registry.serve_forever,daemon=True).start()
    try:
        environment={'HOME':str(root/'home'),'XDG_CONFIG_HOME':str(root/'config'),'XDG_STATE_HOME':str(root/'state'),
                     'XDG_CACHE_HOME':str(root/'cache'),'TMPDIR':str(root/'tmp'),
                     'PATH':str(root/'safe-bin')+os.pathsep+os.environ['PATH'],'LC_ALL':'C',
                     'DEPENGINE_REAL_018_NATIVE_GUARD':str(native_guard),
                     'npm_config_prefix':str(root/'npm-prefix'),'npm_config_cache':str(root/'npm-cache'),
                     'npm_config_registry':f'http://127.0.0.1:{registry.server_port}',
                     'npm_config_audit':'false','npm_config_fund':'false','npm_config_update_notifier':'false',
                     'npm_config_log_level':'error','npm_config_fetch_retries':'0','npm_config_fetch_timeout':'10000',
                     'PIPX_HOME':str(root/'pipx-home'), 'PIPX_BIN_DIR':str(root/'pipx-bin'),
                     'PIP_INDEX_URL':f'http://127.0.0.1:{registry.server_port}',
                     'PIP_DISABLE_PIP_VERSION_CHECK':'1'}
        def check(label, res, condition):
            print(f'CHECK {label}: {condition}', flush=True)
            log.append({'label':label,'result':res,'passed':bool(condition)})
            if not condition: raise AssertionError(label+': '+json.dumps(res,indent=2)[-5000:])
        def dep(label, kind, schema, *, expected_exit=0, expected=None):
            args=[binary,kind]
            if kind=='why': args.append('probe')
            if kind=='remove': args.append('probe')
            args+=['--schema',schema]
            if kind != 'remove': args+=['--no-catalog','--no-manifest']
            args+=['--json']
            print(f'RUN {label}: {args[1]}', flush=True)
            r=command(args,env=environment,cwd=root/'work')
            print(f'DONE {label}: {r["exit"]}', flush=True)
            obj=json_output(r['stdout'])
            assertion=r['exit']==expected_exit and (expected is None or expected(r,obj))
            check(label,{**r,'parsed':obj},assertion)
            return obj
        base=root/'work'/'schema.toml'
        base.write_text(f'''schema_version = 1
[defaults]
method_order = ["native", "npm"]
[tools.probe]
version = "1.2.3"
method_only = ["native", "npm"]
native = {{ pkg = "{NAME}" }}
npm = {{ pkg = "{NAME}" }}
''')
        log.append({'environment':{'npm_prefix':environment['npm_config_prefix'],'registry':'127.0.0.1:dynamic','home':str(root/'home')}})
        def npm_ls():
            r=command(['npm','ls','-g','--depth=0','--json'],env=environment,cwd=root/'work')
            return r,json_output(r['stdout'])
        _,initial=npm_ls()
        check('initial npm empty',initial,NAME not in initial.get('dependencies',{}))
        why=dep('exact version why', 'why',base,expected=lambda r,o: 'skip_capability' in r['stdout'] and 'npm' in r['stdout'])
        dep('real npm install', 'install',base,expected=lambda r,o: r['exit']==0)
        check('skipped native did not sync apt index',
              {'stderr':log[-1]['result']['stderr']},
              'syncing package index' not in log[-1]['result']['stderr'])
        inventory,listed=npm_ls()
        check('real npm inventory version',listed,listed.get('dependencies',{}).get(NAME,{}).get('version')=='1.2.3')
        dep('real npm status','status',base,expected=lambda r,o: 'installed' in r['stdout'])
        external=command(['npm','install','-g',f'{NAME}@2.0.0'],env=environment,cwd=root/'work')
        check('external npm upgrade to 2.0.0',external,external['exit']==0)
        _,listed=npm_ls()
        check('external version observable',listed,listed.get('dependencies',{}).get(NAME,{}).get('version')=='2.0.0')
        dep('status detects external version drift','status',base,
            expected=lambda r,o: 'outdated' in r['stdout'].lower() or 'drifted' in r['stdout'].lower() or 'broken' in r['stdout'].lower())
        dep('remove refuses drifted version','remove',base,expected_exit=1,
            expected=lambda r,o: NAME in r['stdout'] or 'probe' in r['stdout'] or 'drift' in r['stderr'].lower())
        external=command(['npm','install','-g',f'{NAME}@1.2.3'],env=environment,cwd=root/'work')
        check('external version restored',external,external['exit']==0)
        # A second manager is now preferred; the guard must prevent an install without invoking pipx.
        base.write_text(f'''schema_version = 1
[defaults]
method_order = ["pipx", "npm"]
[tools.probe]
method_only = ["pipx", "npm"]
pipx = {{ pkg = "{NAME}" }}
npm = {{ pkg = "{NAME}", version = "1.2.3" }}
''')
        dep('cross manager preference conflict why','why',base,expected=lambda r,o: 'tracked_method_conflict' in r['stdout'])
        dep('cross manager preference conflict install','install',base,expected_exit=1,expected=lambda r,o: 'tracked_method_conflict' in r['stdout'] or 'previous' in r['stdout'].lower() or 'tracked' in r['stdout'].lower())
        _,listed=npm_ls()
        check('npm state preserved after blocked switch',listed,listed.get('dependencies',{}).get(NAME,{}).get('version')=='1.2.3')
        check('pipx installed package directory remains empty',{'venvs':list(map(str,(root/'pipx-home'/'venvs').glob('*')))},not list((root/'pipx-home'/'venvs').glob('*')))
        # Return to npm; remove should use recorded npm owner and clean isolated prefix.
        base.write_text(f'''schema_version = 1
[tools.probe]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "1.2.3" }}
''')
        dep('real npm remove','remove',base,expected=lambda r,o: 'removed' in r['stdout'])
        _,listed=npm_ls()
        check('npm removed',listed,NAME not in listed.get('dependencies',{}))
        # npm fails with a nonzero status for a nonexistent registry package.
        # Remove the earlier scenario's lock: this is a new independent intent.
        (root/'work'/'depengine.lock').unlink(missing_ok=True)
        # depengine must not try another manager when npm may have started mutating.
        base.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm", "pipx"]
[tools.probe]
method_only = ["npm", "pipx"]
npm = {{ pkg = "depengine-does-not-exist-018", version = "1.2.3" }}
pipx = {{ pkg = "depengine-does-not-exist-018" }}
''')
        dep('real npm failure blocks pipx fallback','install',base,expected_exit=1,expected=lambda r,o: 'npm' in r['stdout'].lower())
        check('pipx did not install after npm failure',{'venvs':list(map(str,(root/'pipx-home'/'venvs').glob('*')))},not list((root/'pipx-home'/'venvs').glob('*')))
        _,listed=npm_ls()
        check('npm not installed after failure',listed,NAME not in listed.get('dependencies',{}))
        check('no native package manager was invoked',{'native_guard':native_guard.read_text() if native_guard.exists() else ''},not native_guard.exists())
        return {'scenarios':log,'registry_requests':events,'runtime':{'npm_version':command(['npm','--version'],env=environment)['stdout'].strip(),'pipx_version':command(['pipx','--version'],env=environment)['stdout'].strip()},'summary':{'passed':sum(bool(a['passed']) for a in log if 'passed' in a),'total':sum('passed' in a for a in log)}}
    finally:
        registry.shutdown();registry.server_close()

if __name__=='__main__':
    arg=argparse.ArgumentParser();arg.add_argument('binary',type=Path);arg.add_argument('outdir',type=Path);ns=arg.parse_args()
    try:
        result=run(ns.binary.resolve(),ns.outdir.resolve())
    except Exception as exc:
        print(type(exc).__name__+': '+str(exc))
        raise
    (ns.outdir/'results.json').write_text(json.dumps(result,indent=2,sort_keys=True)+'\n')
    normalized={'checks':{item['label']:item['passed'] for item in result['scenarios'] if 'label' in item},
                'manager_versions':result['runtime'],
                'registry_requests':result['registry_requests'],
                'summary':result['summary']}
    (ns.outdir/'observed.json').write_text(json.dumps(normalized,indent=2,sort_keys=True)+'\n')
    print(json.dumps({'summary':result['summary'],'registry_requests':len(result['registry_requests'])},indent=2))
