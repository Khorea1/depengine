# Comparative partial-install 035: a manager that mutates, then reports failure

Status: **investigation; Gate C's surviving-partial-install branch, plus a scoped Gate D count**

Date: 2026-11-26

Code baseline: `c1b9f22` (delivery 034), metapac 0.10.3, Debian container with npm 9.2.0

Evidence: [probe, image and raw transcripts](alternative-partial-failure-035/README.md)

Scope: one Linux container host, one npm fixture served from a loopback
registry, one logical tool. No host mutation outside the container.

## Why this exists

[033](2026-11-23-alternative-lifecycle-033.md) left Gate C partial because
npm 9.2.0 removed its staging entry after a `SIGKILL`, so the comparison showed a
conservative refusal versus a safe retry rather than a surviving partial
installation. It named the next experiment: a manager that **mutates and then
reports failure**, compared on the same fixture. [019](2026-11-22-real-postinstall-failure-019.md)
already proved depengine's own behavior on that fixture (real npm postinstall
writes an external marker, exits 42, depengine refuses the fallback and
persists no success). This probe runs the same fixture against metapac on one
disposable image, so both tools act on identical manager behavior.

## Method

The fixture package's `postinstall` **appends** a line with a timestamp and pid
to `/tmp/partial-side-effect-035` and exits 42. Appending makes repetition
visible; a marker file that is merely rewritten would hide a second run.
`npm pack` produces the tarball, a loopback registry serves the packument with
`hasInstallScript` and a `shasum`, and each scenario uses its own npm prefix,
cache and depengine state root.

| # | Scenario | What is measured |
|---|---|---|
| 1 | depengine install, then retry | side-effect count, inventory, persisted state, `audit`, retry exit |
| 2 | depengine `forget`, then install | what an explicit release authorizes and costs |
| 3 | metapac `sync`, rerun, `unmanaged`, `clean` | side-effect count, inventory, reported state, cleanup result |

## Observations

| Fact | depengine | metapac 0.10.3 |
|---|---|---|
| First install/sync exit | 1, `install outcome unknown after invoking npm` | 1, `command failed: npm install --global ...` |
| External side effect after first attempt | 1 line | 1 line |
| npm inventory / global binary after failure | empty / absent | empty / absent |
| Durable record of the unfinished attempt | `install_attempts.partial` with method and start time | none |
| Second attempt without operator action | **refused**, exit 3, no npm invocation | executed, npm postinstall ran again |
| External side effects after that second attempt | **1** (unchanged) | **2** |
| Read-only inventory view | `audit` reports `E_INSTALL_ATTEMPT_UNRESOLVED` with method, start time and `forget` remediation; `status` still says `missing` | `unmanaged` reports none |
| Cleanup | not attempted; blocked state preserved | `clean --no-confirm` exits 0, side effect remains |

npm 9.2.0 also removed its own package entry after the failed `postinstall`, so —
as in 019 and 033 — no **surviving package inventory entry** was reproduced on
this version. What survives is the external effect the manager cannot undo.
That effect, not a leftover package, is what both tools leave behind; only
depengine records that it happened.

## What this establishes

- **Gate C, mutate-then-fail branch:** depengine converts an unknown installer
  outcome into a durable, inspectable refusal; metapac has no such boundary and
  its next `sync` re-invokes the failing installer, repeating an external side
  effect. This is a behavioral difference under identical manager behavior, and
  it is the strongest form of Gate C measured so far.
- **The cost of `forget` is explicit and observable:** after
  `depengine forget partial`, the next install runs again and the side-effect
  count rises to 2. `forget` is an operator authorization to retry, not a
  silent repair.
- **A diagnostic contradiction that the probe exposed:** `audit` previously
  told the operator both "run `depengine install --only partial`"
  (`W_TOOL_MISSING`) and "do not retry before `forget`"
  (`E_INSTALL_ATTEMPT_UNRESOLVED`) in the same report. Delivery 035 now points
  the missing-tool remediation at inspection and `forget` whenever an
  unresolved attempt exists, and no longer prints `npm/npm` when the method and
  kind are equal. The fix is diagnostic only.

## Gate D, scoped count

033 recorded Gate D (maintenance and integration cost) as unmeasured. A full
measurement needs contributor time, review load and upgrade churn over time,
none of which this sandbox can observe. The scoped static count is recorded
here because it is cheap and constrains the claim:

| Measure | depengine | metapac 0.10.3 |
|---|---|---|
| Configuration for one new tool | 4-line `[tools.<name>.<method>]` schema entry, or a recipe; 47 curated recipes exist | one line in a group file |
| Source for one npm backend | shared ecosystem base plus method contracts; `internal/ecosystem` 5,864 non-test lines (+7,612 test lines), `internal/exec` 9,332 non-test lines, `internal/methodkind` 1,547 non-test lines | `src/backends/npm.rs` 154 lines; 23 backends, 4,470 backend lines; 5,801 total source lines |

The honest conclusion: on this count depengine costs **more** continuing
maintenance per manager and per tool than metapac, and its extra machinery is
the ownership/refusal/attempt layer the probe above exercises. Gate D is
therefore **not** evidence in depengine's favor; it remains a cost that the
safety behavior must justify.

## What this does not establish

- No surviving partially installed **package** was reproduced on npm 9.2.0; the
  surviving effect is external to the manager. A manager that leaves its own
  package entry behind was not exercised.
- One fixture, one manager, one container image. No Arch, Termux, Windows, WSL,
  Cargo, pipx, native packages or two-real-manager duplication.
- metapac's `sync` and `clean` are its documented, explicit operations. The
  comparison records behavior; it does not claim metapac is unsafe when used as
  designed.
- Gate D here is a scoped line/config count, not measured contributor effort.
- `status` intentionally still reports only `missing`; the unresolved attempt is
  visible through `audit`, which the roadmap records as a deliberate 034
  decision.

## Decision input

The viability bet survives another concrete test: against a real manager that
mutates then fails, depengine preserves the unknown outcome and refuses to
repeat it, while the closest declarative alternative re-runs the installer. The
same fixture shows depengine's maintenance surface is larger. Therefore:
**continue the correctness-first, narrow-scope work; keep the feature freeze; do
not claim lower total maintenance.** The next evidence worth collecting is a
manager that leaves its own package entry behind after failure, and a real
non-npm backend, before any broader platform claim.
