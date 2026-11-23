# Delivery 018 — real npm integration and legacy-lock version repair

**Baseline:** delivery 017 (`063264de`). **Date:** 2026-11-22 (America/Recife).
**Scope:** verify previously delivered safety contracts with an actual package
manager and repair directly observed regressions. No new methods, recipes or
user-facing features.

## Findings

1. **Confirmed new bug in 017.** An explicit tool-level `version = "1.2.3"`
   plus a versionless npm method was incorrectly handled as a mutable
   registry selector by lock v1. Depengine resolved the `latest` dist-tag
   (`2.0.0`) and set `LockedVersion` while the runtime projected the exact
   `1.2.3` from the tool. `ResolvePlan` refused the inconsistent request:
   `npm: locked version requires an unversioned request`. No npm install
   occurred in that baseline.
2. **Confirmed premature native housekeeping.** An exact-version-ineligible
   native candidate caused `apt-get update` before the executor skipped it.
   That operation is not appropriate when the method cannot be selected. A
   baseline APT index sync was attempted; **there was no APT package install**.
3. **Corrected the boundary.** `ResolveLegacyV1`, `ValidateFrozen` and
   `ApplyLegacyV1` now treat explicit tool-wide versions as exact requests,
   not mutable npm/pnpm/Yarn selectors. Clearing obsolete mutable pin fields
   prevents them from surviving lock merging. Native index synchronization
   and elevation preflight ignore candidates that fail the same static
   version-capability check used during execution.
4. **Real-manager acceptance.** On Debian 13 with npm 10.9.2, pipx 1.7.1,
   locally packed versions `1.2.3` and `2.0.0`, and a loopback registry,
   all 21 checks in `real-manager-018/observed.json` passed. npm actually
   installed and removed `1.2.3` in an isolated prefix. An external npm
   change to `2.0.0` produced observable drift and blocked removal. Restoring
   `1.2.3` enabled removal. Preference change to pipx was blocked, and a real
   npm 404 did not start a pipx install.

## Verification boundary

The npm and pipx binaries were real. Only npm made package installation and
removal calls. pipx was involved in discovery and read-only inventory; its
cache directories may be initialized but no pipx tool environment was
created. APT/dpkg/sudo are explicitly guarded against invocation in the
reproducible fixture. This is **not** a test of real partial mutation and
fallback, nor a real test on Arch, Termux, or Windows. Registry data and
packages were controlled; the public npm registry was not contacted.

Regression tests cover npm, pnpm and Yarn v1 exact-version handling, frozen
stale-pin rejection, adapter plan acceptance, and native preflight. The full
Go test suite, build, vet and focused race tests are separate validation
gates and their completion must be reported for the delivered revision.

Run locally via [the test harness](real-manager-018/README.md). Its normalized
observed fixture records the 21 checks and manager versions. The raw command
logs remain in the disposable run directory and are not repository evidence
about operating systems that were not actually executed.

## Remaining gates

Real partially mutating manager failures, native package installation in
throwaway OS images, and native Windows/Termux coverage remain unverified.
Broad release claims and new features/integrations stay frozen until these
release gates are met. Do not translate these npm results into universal
safety guarantees for every adapter.
