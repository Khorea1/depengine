# Delivery 019 — real npm postinstall failure and fallback safety

**Baseline:** 018, commit `740851ff`. **Date:** 2026-11-22 (America/Recife).
**Scope:** real-manager acceptance for the existing 015 fail-closed fallback
contract. No changes to production code, adapters, recipes or supported hosts.

## Why this is the priority

Delivery 018 established real npm install/remove, version drift, tracked
method-change blocking, and a failed npm registry lookup. A 404 can occur
before npm has changed the system, so it did **not** establish the critical
risk from 010: retrying with another manager after an installer has already
produced effects. Before adding more backends or claiming a platform matrix,
exercise the strongest available local counterexample.

## Executed acceptance scenario

A local registry serves `depengine-partial-failure-019@1.2.3`. Its tarball and
registry metadata both declare `postinstall = "node postinstall.js"`; the script
writes `postinstall-side-effect.txt` to the probe's isolated directory and
exits code 42. That marker is outside npm's prefix and is deliberately not
cleaned up by npm. The schema lists npm first and pipx second. `why` confirms
both candidates are viable (`would_install`) before mutation.

The depengine CLI invoked **real npm install**, which downloaded the tarball,
executed the `postinstall` script, and received npm exit 42. The external
marker existed afterward; npm 10.9.2 cleaned its own package entry from the
isolated global inventory. depengine reported `install outcome unknown after
invoking npm`, terminated without trying pipx, and did **not** persist a
successful tool-state entry. The pipx guard permitted real inventory reads
and would have blocked any attempted mutation; its log showed only
`list --json`. Native package managers were not invoked.

The committed [normalized evidence](real-manager-019/observed.json) records
**10/10 checks**. [The harness](real-manager-019/README.md) retains exact
commands, terminal output and the side-effect marker in each disposable run.

## Fixture pitfalls that must not become product claims

- An uninitialized npm prefix (missing `lib/node_modules`) caused a failed
  `npm ls` and sent selection toward pipx **before npm installation**. This was
  a test fixture error; the final probe creates the directory explicitly.
- A registry manifest without `scripts`/`hasInstallScript` caused npm to
  install the tarball successfully *without running postinstall*, even though
  the tarball included the script. This was incomplete test registry metadata;
  the final registry advertises the script and verifies its marker and exit 42.
- A test that merely sees `npm install` exit nonzero or no pipx installation
  is insufficient. The final checks verify the actual side effect, an eligible
  second manager, the terminal unknown-outcome diagnostic and the absence of
  a successful depengine state entry.

## Release conclusion and remaining risk

This is **positive evidence for the existing fail-closed contract on one real
npm postinstall failure**. It does not prove universal adapter safety, npm
transactional rollback, exact physical ownership after a crash, safe automatic
retry, or the same behavior on native managers. The path from 010 that
created surviving *double package installations* is still only reproduced
with controlled fake managers, not real Cargo/npm or two real managers.

**Next meaningful gates:** native-manager mutation/reconciliation in a
throwaway OS image (Docker/Podman or a separately controlled VM), real
cross-manager outcomes and installation ownership after interrupted
operations, then other hosts when a runner exists. New features, methods,
recipes and integrations remain frozen. Avoid altering the host's APT
installation to compensate for the lack of an isolated native image.
