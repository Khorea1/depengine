# Comparative probe: depengine vs metapac

This directory contains the executable evidence behind
[research 2026-11-23 alternative lifecycle 033](../2026-11-23-alternative-lifecycle-033.md).
It runs one disposable Linux host per scenario with two real managers (npm and
pipx) and compares depengine against [metapac](https://github.com/ripytide/metapac)
0.10.3, the closest documented cross-manager declarative tool in the
[viability review](../2026-11-22-product-viability-review.md).

Nothing here mutates the host. Each scenario is a fresh `docker run --rm`
container built from `Dockerfile` (`rust:1-bookworm` + Debian node/npm, pipx,
metapac from its pinned crates.io release). depengine is built from the current
working tree with `CGO_ENABLED=0`.

## Run

```sh
docker build -t depengine-probe-033 .
python3 probe.py        # all scenarios
python3 probe.py 5      # one scenario
```

The script rewrites `observed.json` with raw transcripts, exit codes and
stderr. Packages are the real npm `cowsay` 1.6.0 and the real PyPI `pipx`
`cowsay` 6.1; both are small, side-effect free, and provide the same command
name.

## Scenarios

1. **metapac, one tool in two backends.** A group file declares `cowsay` for
   both npm and pipx. metapac installs both. `cowsay` resolves to the npm copy
   (1.6.0); the pipx copy lives in `~/.local/bin` (6.1) and is shadowed.
   Removing the npm declaration and running `clean` uninstalls the npm copy and
   leaves the pipx copy present but no longer resolvable via `PATH`.
2. **metapac, pre-existing package.** `npm install -g cowsay` runs outside
   metapac, then an empty group file is declared. `metapac clean` removes the
   package it never installed.
3. **depengine, pre-existing package.** The same external npm install is found
   by `depengine install` and reported as `observed`. `depengine remove` refuses
   (`depengine did not install it`) and the package stays installed.
4. **depengine, preference change.** Install with `method_prefer =
   ["npm", "pipx"]`, then change to `["pipx", "npm"]`. The second install is
   refused as an implicit cross-method migration; no pipx duplicate appears.
5. **Portable schema, per-host method.** One unchanged schema with `pipx`
   preferred. With pipx masked, depengine installs npm; with pipx available it
   installs pipx. metapac's equivalent (both backends enabled, same group files)
   installs npm on the masked host, errors on the missing pipx backend, then
   installs a second pipx copy once the backend exists.
6. **depengine, cross-kind same package name.** Two logical tools, one using
   npm and one using pipx, both with `pkg = "cowsay"`, install two physical
   copies. Removing the npm tool removes only the npm copy. Cross-kind overlap
   remains unknown, exactly as ADR-010 documents.
7. **Interrupted npm postinstall.** A local registry serves a fixture whose
   postinstall writes a marker and sleeps; the npm process is `SIGKILL`ed once
   the marker exists. metapac's retry reinstalls and succeeds because npm 9
   left no inventory entry. depengine reports the outcome as unknown, persists
   no success, and the retry exits 3 with an unresolved-install-attempt block
   until an explicit `forget`. depengine also refuses to adopt the package
   metapac had installed before the interruption.

## Limits

- One Linux container image, two managers, one package name. Not Arch, Termux,
  Windows, WSL or hardware-dependent policy.
- Scenario 5 simulates two hosts by masking the pipx binary in one container;
  it demonstrates method selection, not multi-host synchronization.
- metapac's `clean` is an explicit, confirmed operation with documented
  destructive semantics, and declaring one tool in two backend groups is user
  configuration. The comparison records behavior and identity mechanisms, not a
  claim that metapac is unsafe when used as designed.
- metapac supports per-hostname backend lists, so part of host-specific policy
  is expressible there; the missing piece is per-tool fallback ordering plus
  duplicate and ownership detection.
- No static analysis or maintenance-cost measurement (Gate D) was run here.
  Gate C is only partially covered: scenario 7 interrupts the installer, but
  npm 9 removed its staging entry, so a *surviving* partially installed package
  was not reproduced, and a manager that mutates and then reports failure
  (019) was not compared.
