# 018: reproducible real-npm lifecycle probe

This fixture executes **real npm**, **real pipx inventory probes**, and the
actual depengine binary on Linux. It does **not** install any package through
APT or pipx, nor emulate Arch, Termux, or Windows. Every npm package is built
locally and served by an HTTP registry bound to `127.0.0.1` on a random port.
All npm global operations use a freshly created temporary prefix; HOME,
XDG state/config/cache, npm cache, and pipx home/bin are isolated as well.

## Reproduce

Requirements: Linux, Python 3, Go 1.27.1+, real `npm` and `pipx` executables
on PATH. Install no upstream packages from the network.

```sh
go build -o /tmp/depengine-real018 .
python3 docs/research/real-manager-018/probe.py \
  /tmp/depengine-real018 /tmp/depengine-real018-new-run
```

The second argument **must not already exist**. The probe saves full
`results.json`, a normalized `observed.json`, and isolated npm/pipx files
under that directory. Inspect `observed.json` and compare the checks to the
[recorded Debian run](observed.json); dynamically chosen ports and HTTP cache
behavior can change the registry request list.

To avoid unexpected host changes if a future regression reintroduces native
index synchronization, the probe prepends explicit fail-closed guards for
`apt-get`, `apt`, `dpkg`, and `sudo`, and checks that none was invoked. The
registry binds only to loopback and the test package has **no lifecycle
scripts**. No production system packages or shared npm installations should
be modified by the probe. Review the script before executing it in another
environment.

## Scope of checks

- The native candidate is rejected by the exact-version capability gate,
  without triggering the native index sync.
- `npm install -g depengine-lifecycle-probe-018@1.2.3`, `npm ls`, and
  `npm uninstall -g` execute against the isolated real npm prefix.
- After a direct real-npm replacement with `2.0.0`, `status` sees drift and
  `remove` refuses the changed installation. After restoring `1.2.3`, removal
  succeeds.
- Changing preference from a tracked npm installation to an available pipx
  method is blocked. pipx may initialize cache directories for read-only
  inventory probes, but no pipx environment is installed.
- A real npm failure on a nonexistent registry package returns a terminal
  error and does not invoke a pipx install.
- No real package manager is forced to fail **after partial mutation**. The
  controlled adapter tests from 015 still cover that separate contract.

## Baseline failure and correction

Against 017 (`063264de`), an exact tool-wide `version = "1.2.3"` with an
unversioned npm method was incorrectly treated as a mutable npm `latest`
request by legacy v1 lock resolution. It resolved the registry's `2.0.0`
`latest` dist-tag and attached `LockedVersion` despite the explicitly
projected `1.2.3`. BaseAdapter.ResolvePlan then refused with
`locked version requires an unversioned request`. The executor also invoked
`apt-get update` before skipping the incapable native method. This baseline
was found by real-manager execution and logs, not inferred from mocks.

The 018 correction prevents v1 mutable package pins for tool-wide exact
versions (npm/pnpm/Yarn), clears stale v1 mutable pins, and rejects their
frozen replay. It also prevents an exact-version-ineligible native candidate
from triggering index sync or elevation preflight. Existing unversioned
registry pinning remains supported.

Limits: only npm installation/removal was exercised on a real manager; pipx
was discovered and used for read-only inventory/decision boundaries, but not
for installing. No real Debian APT install, Arch, Termux, Windows, or genuine
partially mutated manager installation was tested.
