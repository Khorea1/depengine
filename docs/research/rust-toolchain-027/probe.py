#!/usr/bin/env python3
"""Real rustup probe: install, observe, no-op, remove a Rust toolchain.

Fully isolated: creates its own HOME, XDG roots, RUSTUP_HOME, CARGO_HOME and a
rustup wrapper that records every invocation. The only download is the
disposable toolchain declared below; host toolchains are never touched.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys

TOOLCHAIN = '1.83.0'
PROFILE = 'minimal'
RUSTUP = '/usr/bin/rustup'

SCHEMA = f'''schema_version = 1

[tools.rust]
[tools.rust.rustup]
pkg = "{TOOLCHAIN}"
profile = "{PROFILE}"
'''

NIGHTLY_SCHEMA = '''schema_version = 1

[tools.nightly]
[tools.nightly.rustup]
pkg = "nightly"
'''

DATED_SCHEMA = '''schema_version = 1

[tools.nightly]
[tools.nightly.rustup]
pkg = "nightly-2026-11-08"
'''

TRUE_SCHEMA = '''schema_version = 1

[tools.rust]
rustup = true
'''

BAD_PROFILE_SCHEMA = f'''schema_version = 1

[tools.rust]
[tools.rust.rustup]
pkg = "{TOOLCHAIN}"
profile = "tiny"
'''


def main(binary, root):
    binary = binary.resolve(strict=True)
    root.mkdir(parents=True, exist_ok=False)
    for name in ('home', 'config', 'state', 'cache', 'temp', 'rustup', 'cargo',
                 'safe-bin', 'work', 'dry-home', 'dry-rustup', 'dry-cargo'):
        (root / name).mkdir()
    log = root / 'rustup.log'
    log.write_text('')
    wrapper = root / 'safe-bin' / 'rustup'
    wrapper.write_text(
        '#!/bin/sh\n'
        'printf "%s\\n" "$*" >> "$DEPENGINE_027_RUSTUP_LOG"\n'
        f'exec {RUSTUP} "$@"\n'
    )
    wrapper.chmod(0o755)

    env = dict(os.environ,
               HOME=str(root / 'home'), XDG_CONFIG_HOME=str(root / 'config'),
               XDG_STATE_HOME=str(root / 'state'), XDG_CACHE_HOME=str(root / 'cache'),
               TMPDIR=str(root / 'temp'),
               RUSTUP_HOME=str(root / 'rustup'), CARGO_HOME=str(root / 'cargo'),
               PATH=str(root / 'safe-bin') + os.pathsep + os.environ['PATH'],
               DEPENGINE_027_RUSTUP_LOG=str(log), LC_ALL='C')
    env.pop('RUSTUP_TOOLCHAIN', None)

    dry_env = dict(env,
                   HOME=str(root / 'dry-home'), XDG_CONFIG_HOME=str(root / 'dry-config'),
                   XDG_STATE_HOME=str(root / 'dry-state'), XDG_CACHE_HOME=str(root / 'dry-cache'),
                   RUSTUP_HOME=str(root / 'dry-rustup'), CARGO_HOME=str(root / 'dry-cargo'),
                   DEPENGINE_027_RUSTUP_LOG=str(root / 'dry-rustup.log'))
    (root / 'dry-config').mkdir()
    (root / 'dry-state').mkdir()
    (root / 'dry-cache').mkdir()
    (root / 'dry-rustup.log').write_text('')

    operations, checks = [], {}

    def run(label, argv, cwd, run_env=env, timeout=420):
        p = subprocess.run([str(a) for a in argv], env=run_env, cwd=cwd,
                           capture_output=True, text=True, timeout=timeout, check=False)
        operations.append({'name': label, 'exit': p.returncode,
                           'stdout': p.stdout[-6000:], 'stderr': p.stderr[-6000:]})
        return p

    def check(label, condition):
        checks[label] = bool(condition)
        print('CHECK', label, bool(condition), flush=True)
        if not condition:
            raise AssertionError(f'{label}: {json.dumps(operations[-3:], indent=2)}')

    def rustup_calls(run_env=env, path=log):
        text = path.read_text()
        return [line for line in text.splitlines() if line.strip()]

    def installed_toolchains(run_env=env):
        p = run(label='rustup-list', argv=[RUSTUP, 'toolchain', 'list'],
                cwd=root / 'work', run_env=run_env)
        names = [line.split()[0] for line in p.stdout.splitlines()
                 if line.strip() and not line.startswith('no installed toolchains')]
        return names

    work = root / 'work'
    (work / 'schema.toml').write_text(SCHEMA)
    (work / 'nightly.toml').write_text(NIGHTLY_SCHEMA)
    (work / 'dated.toml').write_text(DATED_SCHEMA)
    (work / 'true.toml').write_text(TRUE_SCHEMA)
    (work / 'bad-profile.toml').write_text(BAD_PROFILE_SCHEMA)

    host_before = subprocess.run([RUSTUP, 'toolchain', 'list'], capture_output=True,
                                 text=True, check=True).stdout

    base = [binary]
    iso = ['--no-manifest', '--no-catalog']

    # 1. Validate the declaration before mutating anything.
    p = run('validate', base + ['validate'] + iso + ['--schema', 'schema.toml'], work)
    check('validate_accepts_rustup_toolchain', p.returncode == 0)

    # 2. Install through depengine.
    p = run('install', base + ['install'] + iso + ['--schema', 'schema.toml'], work)
    check('install_exits_zero', p.returncode == 0)
    check('install_reports_rust_installed', 'rust' in (p.stdout + p.stderr).lower())
    calls = rustup_calls()
    canonical = f'toolchain install {TOOLCHAIN} --no-self-update --profile {PROFILE}'
    check('install_uses_declared_selector_and_profile', canonical in calls)
    check('install_never_self_updates_rustup', all('self' not in c or '--no-self-update' in c for c in calls))
    check('installed_toolchain_visible_in_isolated_home',
          any(name.startswith(TOOLCHAIN + '-') for name in installed_toolchains()))
    installs = [c for c in calls if c.startswith('toolchain install')]
    check('install_invoked_once', len(installs) == 1)

    # 3. The observed toolchain satisfies a second install without mutating.
    p = run('install-again', base + ['install'] + iso + ['--schema', 'schema.toml'], work)
    check('second_install_exits_zero', p.returncode == 0)
    check('second_install_reports_already_installed',
          'already installed' in (p.stdout + p.stderr).lower())
    check('second_install_does_not_reinstall',
          len([c for c in rustup_calls() if c.startswith('toolchain install')]) == 1)

    # 4. check/why reconcile against the isolated host.
    p = run('check', base + ['check', 'rust', '--live'] + iso + ['--schema', 'schema.toml'], work)
    check('check_reports_satisfied', p.returncode == 0)
    p = run('why', base + ['why', 'rust'] + iso + ['--schema', 'schema.toml'], work)
    check('why_names_rustup_method', 'rustup' in p.stdout.lower())
    check('why_names_the_toolchain', TOOLCHAIN in p.stdout)

    # 5. Channel selectors are not satisfied by an exact-release toolchain.
    p = run('check-nightly', base + ['check', 'nightly', '--live'] + iso + ['--schema', 'nightly.toml'], work)
    check('bare_nightly_is_not_satisfied_by_release', p.returncode != 0)
    p = run('check-dated', base + ['check', 'nightly', '--live'] + iso + ['--schema', 'dated.toml'], work)
    check('dated_nightly_is_not_satisfied_by_release', p.returncode != 0)

    # 6. Profile is install-time only: it alone does not trigger a reinstall.
    (work / 'profile-complete.toml').write_text(SCHEMA.replace(f'"{PROFILE}"', '"complete"'))
    p = run('install-profile-change',
            base + ['install'] + iso + ['--schema', 'profile-complete.toml'], work)
    check('profile_change_reports_already_installed',
          p.returncode == 0 and 'already installed' in (p.stdout + p.stderr).lower())
    check('profile_change_does_not_reinstall',
          len([c for c in rustup_calls() if c.startswith('toolchain install')]) == 1)

    # 7. Invalid declarations fail closed before any mutation.
    p = run('validate-true', base + ['validate'] + iso + ['--schema', 'true.toml'], work)
    check('rustup_true_is_rejected', p.returncode != 0)
    p = run('validate-bad-profile', base + ['validate'] + iso + ['--schema', 'bad-profile.toml'], work)
    check('unsupported_profile_is_rejected', p.returncode != 0)

    # 8. Dry run on a clean isolated host must not download or install.
    p = run('dry-run', base + ['install', '--dry-run'] + iso + ['--schema', 'schema.toml'],
            work, run_env=dry_env)
    check('dry_run_exits_zero', p.returncode == 0)
    check('dry_run_mentions_rustup_method', 'rustup' in (p.stdout + p.stderr).lower())
    check('dry_run_runs_no_install',
          not any(c.startswith('toolchain install') for c in rustup_calls(run_env=dry_env,
                                                                          path=root / 'dry-rustup.log')))
    check('dry_run_leaves_no_toolchain', installed_toolchains(run_env=dry_env) == [])

    # 9. Removal uninstalls exactly the managed toolchain.
    p = run('remove', base + ['remove', 'rust', '--schema', 'schema.toml'], work)
    check('remove_exits_zero', p.returncode == 0)
    check('remove_uninstalls_declared_toolchain',
          f'toolchain uninstall {TOOLCHAIN}' in rustup_calls())
    check('toolchain_absent_after_remove', installed_toolchains() == [])
    uninstalls = len([c for c in rustup_calls() if c.startswith('toolchain uninstall')])
    p = run('remove-again', base + ['remove', 'rust', '--schema', 'schema.toml'], work)
    check('second_remove_does_not_uninstall_again',
          len([c for c in rustup_calls() if c.startswith('toolchain uninstall')]) == uninstalls)

    # 10. The host's own toolchains were never touched.
    host_after = subprocess.run([RUSTUP, 'toolchain', 'list'], capture_output=True,
                                text=True, check=True).stdout
    check('host_toolchains_unchanged', host_before == host_after)

    # 11. No stray toolchain remains in the isolated home.
    check('isolated_home_left_empty', installed_toolchains() == [])

    print(f'CHECKS {sum(checks.values())}/{len(checks)}', flush=True)
    (root / 'observed.json').write_text(json.dumps(
        {'binary': str(binary), 'checks': checks, 'operations': operations}, indent=2))
    if not all(checks.values()):
        sys.exit(1)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', required=True, type=Path)
    parser.add_argument('--out', required=True, type=Path)
    args = parser.parse_args()
    main(args.binary, args.out)
