# Viability 011: error-phase regression probe

**No production code is changed.** This deliberately tests a *proposed*
fail-closed contract against the current unsafe behavior and a **temporary**
prototype using Go's `-overlay` flag. The prototype does not modify the
checkout or install software; it is not approved as a fix.

## Run

Use the repository's pinned Go toolchain and offline dependencies. From the
repository root:

```sh
python3 docs/research/viability-011/probe.py --output /tmp/depengine-viability-011
```

The output directory must not already exist. The script writes four `.log`
files and a `result.json`; it only reads production files. Go's temporary
file overlay adds `contract_probe_test.go.fixture` to `internal/exec` for the
test run without committing a failing Go test to the suite.

Runs:

1. **Baseline contract**: one safe pre-mutation resolver error should allow
   fallback; two post-install generic failures should stop it. Current code
   passes the first and fails the two safety assertions (**expected red**).
2. **Temporary prototype contract**: replace only the final untyped
   `InstallResolved` error branch with a terminal failure using an overlay.
   All three proposed assertions pass (**targeted green**).
3. **Baseline suite**: existing `internal/exec` tests pass.
4. **Prototype suite**: existing tests expose regressions. These regressions
   are part of the result, not test infrastructure errors.

The script checks the exact source anchor and refuses to build a prototype if
it changed. Inspect `observed.json` for the results from 2026-11-22. Go and
Python are required; no network, manager, root, or container is required.

Do not copy the prototype overlay into the main tree. Its goal is to show the
compatibility impact of a simplistic safety patch, not to ship that patch.
