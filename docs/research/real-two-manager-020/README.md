# 020 — Real two-manager lifecycle acceptance (npm + pipx)

This is a **real-manager**, **single-host** acceptance probe. It runs a real
depengine binary, real npm 10.x and real pipx 1.7.x. A loopback HTTP server
serves a locally packed npm package, a manually assembled, valid Python wheel
with a console-script entrypoint, and the Python `pip` bootstrap wheel already
installed on the host. The npm and pipx packages use **different physical
package names**, but represent the same logical depengine tool (`probe`).

## Reproduce on a suitable Debian/Linux environment

The reference run used Debian 13, Go 1.27.4, npm 10.9.2, pipx 1.7.1, and Python
3.13. The fixture specifically requires an offline `pip-*.whl` under
`/usr/share/python-wheels/`. This is a **fixture dependency**, not an adapter
requirement; other systems may need a different isolated pip bootstrap.

From the repository root, with Go dependencies already available:

```sh
go build -o /tmp/depengine-real020 .
python3 -B docs/research/real-two-manager-020/probe.py \
  /tmp/depengine-real020 /tmp/depengine-real020-unique-run
```

The output directory **must not exist**. The program creates disposable HOME,
XDG config/state/cache, TMPDIR, npm global prefix/cache, pipx home/bin, and
both package artifacts. It sets the npm registry and Python index to its
loopback HTTP server. The pipx shared-environment `pip >= 23.1` upgrade also
resolves from that server, using the host's existing `/usr/share/python-wheels`
wheel, so no external registry is required. It does not download packages
from PyPI or npmjs. It shadows common native package-manager commands with
fail-closed PATH guards; the test asserts none were invoked. These guards do
not intercept absolute host paths: **review the fixture before using it on a
machine that is not disposable**.

Output files are `observed.json` (normalized, commit-safe evidence) and
`commands.json` (full local paths, exit codes and truncated stdout/stderr).
The latter is *not* committed. The committed
[`observed.json`](observed.json) records 41/41 assertions, reproduced twice
from independent fresh output directories with byte-identical normalized
results. `commands.json` is retained only in the local test output directory.

## Scenarios

1. Start with empty, isolated npm and pipx inventories.
2. Declare one tool with npm first, pipx second. Install npm via depengine;
   verify npm version 1.2.3, executable entrypoint, tracked method, and
   satisfied `status`.
3. Put pipx first and run `why`/`install`. Confirm that both report the
   tracked-method conflict rather than installing a second package. Verify
   npm ownership, npm inventory and empty pipx inventory are unchanged.
4. Restore the npm-only method; remove via depengine; verify physical absence
   and cleared state.
5. Declare the same logical tool with pipx first. Install the wheel via
   **real pipx**, verify version 1.2.3, pipx CLI entrypoint, tracked method
   and satisfied `status`.
6. Put npm first. Repeat the conflict and inventory/ownership assertions in
   the opposite direction.
7. Restore pipx-only; remove via depengine; verify both inventories and
   persistent tracked state are clear. Verify native guards were not used and
   pipx's bootstrap fetched pip from the loopback index.

## Conclusions and limits

**Positive evidence:** the integration uses both real package managers for
install/remove, with real inventory and version observation; the
cross-manager preference guard works in both directions and preserves tracked
identity until the recorded manager performs the removal.

**Not established:** two ecosystems installing the same executable/resource;
concurrent access; ownership of a preexisting external installation; forced
process termination or interrupted state writes; partial mutations by pipx;
real native package-manager installs; Cargo; Arch, Termux or Windows; or safe
implicit migration. Preference changes are intentionally **refused**, not
migrated. Do not infer cross-platform release readiness from this result.

An earlier test fixture failed during pipx's shared `pip` upgrade, because the
isolated index contained the application wheel but not `pip >= 23.1`. That was
an incomplete fixture, not a depengine production defect. The accepted test
serves the offline pip wheel from the same loopback server and proves the
bootstrap actually requested it.
