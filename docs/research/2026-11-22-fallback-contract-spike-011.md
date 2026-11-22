# Depengine viability 011: error-phase contract feasibility spike

**Date:** 2026-11-22. **Base:** `8c6005da` (delivery 010). **Status:**
feature freeze continues. This is a correctness **investigation only**: no
production package, adapter, recipe, or schema contract is modified.

Continuation of [the black-box partial-mutation demonstration](2026-11-22-viability-demonstration-010.md).
The question is **not** whether other managers are better, but whether safe
fallback can be implemented without collapsing intentional cross-manager
choice and established behavior.

## Findings: code boundary, not installation-manager folklore

Reviewed `internal/exec/attempt.go`, `terminal.go`, `batch.go`,
`replacement.go`, `adapter.go`, and relevant tests.

- `ResolvePlan` / `CheckHostCompatibility` are contractually read-only. Ordinary
  resolution/availability failures can safely choose another candidate;
  terminal integrity/ambiguity errors are already blocked.
- `installCandidate` calls `InstallResolved` after the commit-intent boundary.
  Without a source transaction, an *untyped* install error falls through to
  `nextMethod` after rolling back any candidate preparation. That rollback
  **does not prove** the target manager had no partial effects. The real CLI
  simulator in delivery 010 exposed the resulting duplicate installations.
- If a source transaction exists, the executor has a more conservative
  unresolved-journal path. Its special recovery path can allow fallback after
  an observation reports that the commit was not applied. The observation
  and rollback guarantees require their own adapter-specific evaluation.
- `runCandidatePreinstall` stops after hook failure; however, a *successful*
  pre-hook may already have caused effects before a later install error. A
  generic "install failed" is insufficient evidence to undo that hook.
- `requireMethodPrerequisites` may install dependencies before the target.
  Source rollback alone does not necessarily undo those dependencies.
- Native `batchNativeInstall` returns `false` on any command error and sends
  the group to serial execution. Re-observation may notice successfully
  installed members, but batch-wide partial effects are not otherwise
  classified in this branch. Treat it as a separate **risk**, not as an
  experimentally demonstrated second bug.
- `replaceCandidate` uses a dedicated replacement journal and terminal
  failures; it must be reviewed separately rather than changed using a
  general fallback rule.

## Controlled red/green/compatibility evidence

Ran three isolated Go assertions against the **real executor** with fake
adapters (no host mutations), first against the original source, then against
an *uncommitted and temporary* one-branch change injected using `go test
-overlay`. The exact test and runner are in [`viability-011/`](viability-011/).
The machine-readable output is [`viability-011/observed.json`](viability-011/observed.json).

| Assertion | Delivery 010 baseline | Temporary fail-closed prototype |
| --- | --- | --- |
| Installer changed fake state, then returned error; no later manager may run | **FAIL:** next manager installed | **PASS:** stopped at first |
| Untyped `InstallResolved` transport error must default to *unknown effects* | **FAIL:** next manager installed | **PASS:** stopped at first |
| `ResolvePlan` errors before mutation still permit candidate fallback | **PASS** | **PASS** |
| Existing `internal/exec` suite | **PASS** | **FAIL:** seven historical expectations |

Seven pre-existing tests fail with the blunt prototype:

1. `TestBatchDoesNotChangeMethodSelection`
2. `TestExecutorFallback`
3. `TestExecutorRunsPreinstallPerCandidateFallback`
4. `TestExecutorFallbackPreinstallDoneTiedToCommittingTransition`
5. `TestExecutorRollsBackAddedSourcesBeforeFallback`
6. `TestExecutorReordersMethodsByExpandedOrder`
7. `TestInstallAvailabilityFailureKeepsFallback`

These tests encode genuine historical use cases, not necessarily safe
semantics. A universal terminal-error change is **not production-ready**.
The red/green result validates that one branch causes the safety problem; it
**does not** validate all adapters, source-rollback paths, native batches or
recovery.

**Verification of this delivery:** `go build ./...`, `go vet ./...`,
`go test ./internal/exec ./internal/config ./internal/app -count=1`,
and two independent runs of the probe passed as expected. A separate
`go test ./... -count=1` invocation exceeded the available timeout after
many packages had passed; the full-suite result is **inconclusive**, not
reported as green. No real host package managers were invoked.
 Conversely, seven regressions do not justify retaining an unsafe
fallback: they identify compatibility behavior requiring explicit migration.

## Proposed contract for an eventual correctness repair

Failure classification must be **phase-sensitive and evidence-based**, not a
substring check or a universal error classifier applied everywhere.

| Phase / evidence | Proposed response | Required proof |
| --- | --- | --- |
| `when`/adapter not available / read-only resolution / package unavailable | Try next eligible candidate, subject to terminal config/integrity errors | No mutating command was started in this candidate |
| Source preparation failed, and complete rollback proved | Fallback may be allowed | No unresolved source or target effects; verify rollback success |
| Pre-hook failure or unverified prerequisite effects | Stop, report effects may remain | No presumption of reversibility for arbitrary scripts |
| Target installer **not entered** / explicitly guaranteed no side effects | Fallback may be allowed | Structured phase/outcome evidence from adapter or executor gate |
| `InstallResolved` returned unknown error, timeout or cancellation **after entry** | **Stop**; preserve method identity and diagnostic; inspect state | Do not infer no-effect from exit code, error text, or a single ambiguous `Observe` |
| Installer succeeds but post-install verification is missing, drifted or unknown | Stop (already done) | Persist/reconcile state before any retry |
| Native batch fails after invocation | Reconcile every member before serial attempt; stop uncertain members | Observe each target using trustworthy manager-specific identity evidence |
| Replacement failed after removal/install boundary | Use replacement journal recovery, never ordinary fallback | Preserve prior ownership and explicit recovery state |

**Important:** `IsTerminalMethodError` is used for *read-only* resolution and
explanations as well as execution. Do **not** redefine all untyped errors as
terminal there: that would lose legitimate pre-mutation fallbacks.

A safe implementation should separate an **installer entry boundary** from
**known-no-effects outcomes**, and surface structured details for recovery.
An adapter must not assert a known-no-effects outcome merely because the
subprocess returned nonzero. Tests should exercise fail-before-entry,
fail-before-mutation-but-after-entry, fail-after-mutation, timeout, duplicate
observations, and rollback failure for each supported method family.

## Next decision gate

1. First prove the branch contract at the executor seam with side-effect
   tracking and typed evidence. Keep the current pre-mutation fallback tests.
2. Audit every adapter's **mutation entry** and whether pre-mutation
   no-effects can be established; do not guess by manager name or CLI exit
   code. Include native batch and method prerequisite behavior.
3. Specify the user-facing outcome for an **unknown-effect** failure. The
   manager/package and suggested inspection command should remain visible;
   do not silently adopt or remove untracked packages.
4. Implement one narrowly scoped correctness repair only when its
   compatibility breakages have deliberately reviewed replacements and the
   full suite is green. Cross-platform disposable integration is required
   before asserting that real managers behave safely.

**Verdict:** product viability remains **unresolved**; feature freeze stands.
The unsafe generic fallback has a confirmed executor cause. A one-line fix
would sacrifice expected fallback behavior, so it should **not** be shipped
without explicit phase/side-effect semantics. This is a safety and
maintainability finding, not justification for expanding the project.
