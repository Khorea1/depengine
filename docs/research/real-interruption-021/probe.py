#!/usr/bin/env python3
"""Exercise SIGKILL of depengine during real npm postinstall, with no host mutations."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import signal
import subprocess
import threading
import time
from urllib.parse import unquote, urlsplit

NAME='depengine-interrupt-021'
VERSION='1.2.3'

def run(argv, env, cwd, timeout=40):
    p=subprocess.run([str(x) for x in argv], cwd=cwd, env=env, capture_output=True, text=True, timeout=timeout)
    return {'exit': p.returncode, 'stdout': p.stdout[-8000:], 'stderr':p.stderr[-8000:]}

def installer_process_rows():
    # The real OS process launcher may create NEW process groups for installers.
    # A kill of depengine's group alone is not sufficient to stop npm.
    result = subprocess.run(['ps', '-eo', 'pid=,ppid=,pgid=,args='],
                            capture_output=True, text=True, check=True)
    rows = []
    for line in result.stdout.splitlines():
        parts = line.strip().split(None, 3)
        if len(parts) != 4:
            continue
        try:
            rows.append((int(parts[0]), int(parts[1]), int(parts[2]), parts[3]))
        except ValueError:
            continue
    return rows


def kill_installer_tree(root_pid):
    rows = installer_process_rows()
    descendants = {root_pid}
    changed = True
    while changed:
        earlier = len(descendants)
        descendants.update(pid for pid, parent, _, _ in rows if parent in descendants)
        changed = len(descendants) != earlier
    # First stop independent descendant process groups (npm starts one);
    # only then kill the depengine process group. Do not signal this harness.
    groups = {pgid for pid, _, pgid, _ in rows
              if pid in descendants and pgid != root_pid}
    if not groups:
        raise RuntimeError('expected a distinct npm process group at postinstall')
    for pgid in sorted(groups):
        try:
            os.killpg(pgid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    try:
        os.killpg(root_pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    return len(groups)


def npm_processes_alive():
    return [command for _, _, _, command in installer_process_rows()
            if command.startswith('npm install ' + NAME + '@')]


def main(binary, root):
    binary=binary.resolve(strict=True)
    root.mkdir(parents=True,exist_ok=False)
    for name in ('home','config','state','cache','temp','npm-prefix','npm-cache','work','pkg','tarballs','safe-bin','pipx-home','pipx-bin'):
        (root/name).mkdir()
    (root/'npm-prefix'/'lib'/'node_modules').mkdir(parents=True)
    block=root/'native-block.log'
    for name in ('sudo','apt-get','apt','dpkg','pacman','dnf','yum','brew'):
        path=root/'safe-bin'/name
        path.write_text('#!/bin/sh\nprintf "%s %s\\n" "$0" "$*" >> "$DEPENGINE_021_NATIVE_BLOCK"\nexit 88\n')
        path.chmod(0o755)
    marker=root/'postinstall-effects.txt'
    env=dict(os.environ, HOME=str(root/'home'), XDG_CONFIG_HOME=str(root/'config'),
        XDG_STATE_HOME=str(root/'state'), XDG_CACHE_HOME=str(root/'cache'), TMPDIR=str(root/'temp'),
        PATH=str(root/'safe-bin')+os.pathsep+os.environ['PATH'],
        DEPENGINE_021_EFFECTS=str(marker), DEPENGINE_021_NATIVE_BLOCK=str(block),
        npm_config_prefix=str(root/'npm-prefix'), npm_config_cache=str(root/'npm-cache'),
        npm_config_audit='false', npm_config_fund='false', npm_config_update_notifier='false',
        npm_config_loglevel='error', npm_config_fetch_retries='0', npm_config_fetch_timeout='5000',
        PIPX_HOME=str(root/'pipx-home'), PIPX_BIN_DIR=str(root/'pipx-bin'),
        PIP_DISABLE_PIP_VERSION_CHECK='1', LC_ALL='C')
    pkg=root/'pkg'
    (pkg/'package.json').write_text(json.dumps({'name':NAME,'version':VERSION,
        'scripts':{'postinstall':'node postinstall.js'},'bin':{NAME:'cli.js'}})+'\n')
    (pkg/'postinstall.js').write_text('''const fs=require('fs');
fs.appendFileSync(process.env.DEPENGINE_021_EFFECTS,'postinstall-entered\\n');
if (process.env.DEPENGINE_021_HOLD==='1') setInterval(()=>{},1000);
''')
    (pkg/'cli.js').write_text('#!/usr/bin/env node\nconsole.log("021");\n')
    (pkg/'cli.js').chmod(0o755)
    packed=run(['npm','pack',pkg,'--json','--ignore-scripts','--pack-destination',root/'tarballs'], env,root/'work')
    if packed['exit']: raise RuntimeError('npm pack '+str(packed))
    tarball=root/'tarballs'/json.loads(packed['stdout'])[0]['filename']
    contents=tarball.read_bytes()
    requests=[]
    class Registry(BaseHTTPRequestHandler):
        def log_message(self,*args): return
        def do_GET(self):
            resource=unquote(urlsplit(self.path).path).lstrip('/')
            requests.append(resource)
            base=f'http://127.0.0.1:{self.server.server_port}'
            if resource in (NAME, NAME+'/latest'):
                data=json.dumps({'name':NAME,'dist-tags':{'latest':VERSION},'versions':{
                    VERSION:{'name':NAME,'version':VERSION,'scripts':{'postinstall':'node postinstall.js'},
                    'hasInstallScript':True,'bin':{NAME:'cli.js'},
                    'dist':{'tarball':f'{base}/{NAME}/-/{tarball.name}', 'shasum':hashlib.sha1(contents).hexdigest()}}}}).encode()
                mime='application/json'
            elif resource==f'{NAME}/-/{tarball.name}':
                data=contents;mime='application/octet-stream'
            else:
                self.send_response(404);self.end_headers();return
            self.send_response(200);self.send_header('Content-Type',mime)
            self.send_header('Content-Length',str(len(data)));self.end_headers();self.wfile.write(data)
    server=ThreadingHTTPServer(('127.0.0.1',0),Registry)
    threading.Thread(target=server.serve_forever,daemon=True).start()
    try:
        base=f'http://127.0.0.1:{server.server_port}'
        env['npm_config_registry']=base
        schema=root/'work'/'schema.toml'
        schema.write_text(f'''schema_version = 1
[defaults]
method_order = ["npm"]
[tools.probe]
method_only = ["npm"]
npm = {{ pkg = "{NAME}", version = "{VERSION}" }}
''')
        cmd=[str(binary),'install','--schema',str(schema),'--no-catalog','--no-manifest','--json']
        firstenv=dict(env,DEPENGINE_021_HOLD='1')
        started=time.monotonic()
        proc=subprocess.Popen(cmd,cwd=root/'work',env=firstenv,stdout=subprocess.PIPE,stderr=subprocess.PIPE,
                              text=True,start_new_session=True)
        while not marker.exists():
            if proc.poll() is not None:
                stdout,stderr=proc.communicate(timeout=2)
                raise RuntimeError('npm hook never executed; exit '+str(proc.returncode)+': '+stderr[-1500:])
            if time.monotonic()-started>22:
                kill_installer_tree(proc.pid)
                raise RuntimeError('npm hook did not begin within 22s')
            time.sleep(.08)
        first_effects=marker.read_text().splitlines()
        # npm uses a different process group on this host. Kill that group
        # explicitly before the parent; leaving it alive would invalidate
        # the post-crash inventory and leak a running postinstall script.
        descendant_groups_killed = kill_installer_tree(proc.pid)
        stdout,stderr=proc.communicate(timeout=4)
        time.sleep(.2)
        npm_orphans = npm_processes_alive()
        # Reject a phantom marker: the package's real npm lifecycle must have entered.
        statefile=root/'state'/'depengine'/'state.json'
        state_before=json.loads(statefile.read_text()) if statefile.exists() else None
        npm_before=run(['npm','ls','-g','--depth=0','--json'],env,root/'work')
        why=run([binary,'why','probe','--schema',schema,'--no-catalog','--no-manifest','--json'],env,root/'work')
        retry=run(cmd,dict(env,DEPENGINE_021_HOLD='0'),root/'work',timeout=40)
        npm_after=run(['npm','ls','-g','--depth=0','--json'],env,root/'work')
        state_after=json.loads(statefile.read_text()) if statefile.exists() else None
        effects_after=marker.read_text().splitlines()
        # Explicit manual reconciliation: inspect externally, remove npm's
        # possibly incomplete package, then acknowledge the blocked attempt.
        cleaned=run(['npm','uninstall','-g',NAME],env,root/'work')
        forgot=run([binary,'forget','probe','--json'],env,root/'work')
        state_forgot=json.loads(statefile.read_text()) if statefile.exists() else None
        resumed=run(cmd,dict(env,DEPENGINE_021_HOLD='0'),root/'work',timeout=40)
        state_resumed=json.loads(statefile.read_text()) if statefile.exists() else None
        after_resume=marker.read_text().splitlines()
        removed=run([binary,'remove','probe','--schema',schema,'--json'],env,root/'work')
        final_inventory=run(['npm','ls','-g','--depth=0','--json'],env,root/'work')
        state_final=json.loads(statefile.read_text()) if statefile.exists() else None
        observed={'first':{'returncode':proc.returncode,'effects':first_effects,
                           'tracked':bool(state_before and 'probe' in state_before.get('tools',{})),
                           'install_attempt':(state_before or {}).get('install_attempts',{}).get('probe'),
                           'preparation_journals':list((state_before or {}).get('preparation_journals',{})),
                           'replacement_transactions':list((state_before or {}).get('replacement_transactions',{})),
                           'npm_inventory':json.loads(npm_before['stdout']).get('dependencies',{}).get(NAME)},
                  'restart':{'exit':retry['exit'],'effects':effects_after,
                             'tracked_method': (state_after or {}).get('tools',{}).get('probe',{}).get('method'),
                             'install_attempt':(state_after or {}).get('install_attempts',{}).get('probe'),
                             'npm_inventory':json.loads(npm_after['stdout']).get('dependencies',{}).get(NAME)},
                  'manual_reconciliation':{
                      'npm_cleanup_exit':cleaned['exit'], 'forget_exit':forgot['exit'],
                      'attempt_after_forget':(state_forgot or {}).get('install_attempts',{}).get('probe'),
                      'fresh_install_exit':resumed['exit'],
                      'attempt_after_success':(state_resumed or {}).get('install_attempts',{}).get('probe'),
                      'tracked_method_after_success':(state_resumed or {}).get('tools',{}).get('probe',{}).get('method'),
                      'effects_after_explicit_reinstall':after_resume,
                      'remove_exit':removed['exit'],
                      'final_npm_installed':NAME in json.loads(final_inventory['stdout']).get('dependencies',{}),
                      'final_tracked': 'probe' in (state_final or {}).get('tools',{}),
                  },
                  'why':{'exit':why['exit']},
                  'native_blocked':block.exists(), 'requests':sorted(set(requests)),
                  'first_stdout_tail':stdout[-3000:], 'first_stderr_tail':stderr[-3000:],
                  'retry_stderr_tail':retry['stderr'][-3000:]}
        checks={
            'npm real postinstall entered before kill':first_effects==['postinstall-entered'],
            'depengine killed by SIGKILL':proc.returncode==-signal.SIGKILL,
            'independent npm process group terminated':descendant_groups_killed>=1,
            'no npm installer orphan after kill':not npm_orphans,
            'first attempt not recorded as completed':not observed['first']['tracked'],
            'entry marker persisted before host mutation':bool(observed['first']['install_attempt']),
            'interrupted npm appears installed':observed['first']['npm_inventory'] is not None,
            'restart blocked':retry['exit']!=0 and 'unresolved install attempt' in retry['stderr'],
            'no implicit adoption':observed['restart']['tracked_method'] is None,
            'marker retained after blocked restart':bool(observed['restart']['install_attempt']),
            'no duplicate postinstall side effects':effects_after==first_effects,
            'external cleanup succeeded':cleaned['exit']==0,
            'explicit forget released entry marker':forgot['exit']==0 and observed['manual_reconciliation']['attempt_after_forget'] is None,
            'explicit fresh install completed':resumed['exit']==0,
            'completed install commits state and marker atomically':observed['manual_reconciliation']['tracked_method_after_success']=='npm' and observed['manual_reconciliation']['attempt_after_success'] is None,
            'explicit reinstall ran postinstall a second time':len(after_resume)==2,
            'completed install removable':removed['exit']==0,
            'final npm inventory empty':not observed['manual_reconciliation']['final_npm_installed'],
            'final state clear':not observed['manual_reconciliation']['final_tracked'],
            'no native system mutations':not block.exists(),
        }
        observed['checks']=checks
        observed['summary']={'passed':sum(checks.values()),'total':len(checks)}
        # Keep a stable, path-free result in the repository. The detailed
        # execution trace stays local and is intentionally not committed.
        normalized = {
            'scope': 'Linux real npm: SIGKILL of installer process tree during postinstall',
            'checks': checks,
            'summary': observed['summary'],
            'first': {
                'sigkill': proc.returncode == -signal.SIGKILL,
                'independent_npm_groups_terminated': descendant_groups_killed >= 1,
                'npm_orphans_remaining': bool(npm_orphans),
                'external_side_effect_recorded': bool(first_effects),
                'npm_inventory_reports_package': observed['first']['npm_inventory'] is not None,
                'tool_state_committed': observed['first']['tracked'],
                'install_attempt_persisted': bool(observed['first']['install_attempt']),
            },
            'automatic_restart': {
                'blocked': retry['exit'] != 0,
                'tool_state_committed': observed['restart']['tracked_method'] is not None,
                'postinstall_repeated': len(effects_after) > len(first_effects),
                'install_attempt_retained': bool(observed['restart']['install_attempt']),
            },
            'manual_reconciliation': {
                'external_cleanup_succeeded': cleaned['exit'] == 0,
                'forget_succeeded': forgot['exit'] == 0,
                'explicit_install_succeeded': resumed['exit'] == 0,
                'install_attempt_cleared_after_success': observed['manual_reconciliation']['attempt_after_success'] is None,
                'remove_succeeded': removed['exit'] == 0,
                'final_installation_absent': not observed['manual_reconciliation']['final_npm_installed'],
            },
        }
        (root/'observed.json').write_text(json.dumps(normalized,indent=2,sort_keys=True)+'\n')
        (root/'trace.json').write_text(json.dumps(observed,indent=2,sort_keys=True)+'\n')
        print(json.dumps(normalized['summary'],sort_keys=True),flush=True)
        if not all(checks.values()):
            raise AssertionError('interruption contract failed: '+str([k for k,v in checks.items() if not v]))
    finally:
        server.shutdown();server.server_close()

if __name__=='__main__':
    p=argparse.ArgumentParser();p.add_argument('binary',type=Path);p.add_argument('output_directory',type=Path)
    a=p.parse_args();main(a.binary,a.output_directory)
