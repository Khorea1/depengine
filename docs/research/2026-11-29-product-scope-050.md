# Decision 050 — reduce and recompose depengine

Date: 2026-11-29. Baseline: `1eb4149`. Revises the scope of
[decision 014](2026-11-22-product-direction-014.md), not its policy-first purpose.
Status: incremental reduction trial; no claim that Gate D is met.

> **Scope revised:** [decision 051](2026-11-30-product-convergence-051.md)
> makes continued independent operation and product convergence definitive,
> cancels the global claim ledger, and supersedes this trial's existential
> review and stop conditions. Historical evidence and completed deliveries
> below remain records of their time.

## Why

[Investigation 045](2026-11-27-gate-d-maintenance-045.md) finds the current
maintenance surface unacceptable under Gate D. Backend code alone does not
account for the difference with metapac. The real partial-install experiments
(including [042](2026-11-27-gatec-apt-partial-042.md)) nevertheless justify
retaining a conservative policy/safety layer. Neither immediate archival nor
continuation of the full universal engine follows from this evidence.

## Responsibility boundary

Keep logical tools, conditional method eligibility, explicit preference,
explanation, recorded actual method, verified removal and stopping on unknown
mutation. Preserve existing contracts for version constraints, foreign ownership
and safe fallback. Prefer refusing ambiguous operations over adding universal
arbitration. Do not build the ADR-010 global claim ledger during this trial.

Delegate distribution, installation, upstream verification and runtime handling
where possible to existing native and specialist managers. Use the existing
`asdf` method with `backend = "aqua"` for suitable mise-managed tools; do not
build another Aqua registry, installer or activation manager. The operator
remains responsible for activation and upstream trust settings. An exact mise
version can be represented by a v2 immutable version identity, but is not a
registry snapshot, checksum pin or dependency lock.

Maintain existing adapters and recipes, but freeze expansion. The current 47
recipes have three direct-distribution exceptions: golang (publisher release
metadata and checksum), kubectl (platform-specific checksums) and nvim
(GitHub archives/AppImage and entrypoints). Retain them until a replacement is
shown to meet the required coverage, trust and lifecycle policy. Do not convert
recipes or remove adapters merely to reduce a line count. Review each exception
against actual operator use and the cost of keeping it.

## Lock retirement sequence

1. Stop generating v1 from `update`: whole-schema update writes a complete v2
   projection; profiled update requires a readable v2 input. No partial v2 lock.
2. Design the replacement for v1 install bootstrap and reached-candidate pins.
   Prove durable identity before effects, no resolution of unreached candidates,
   safe fallback and correct frozen coverage. Do not force eager whole-schema
   resolution or manufacture a complete v2 projection from a partial install.
3. Switch the install writer only after that replacement passes regression and
   disposable lifecycle tests. Retain reading and replay of existing v1 locks.
4. Designate an incompatible release and deprecation window before removing the
   v1 reader, validation and application paths. Release and dates are not yet
   decided. Keep explicit whole-schema migration documented and tested.

## Review and stop conditions

Use a bounded maintenance trial, not a rewrite. Proposed initial review window:
30 days with a four-hour weekly maintenance budget, subject to owner confirmation.
Record actual maintenance time, defects, release/check costs, supported workflows,
code surface removed and any safety regressions. Prioritize the owner's Debian/
Mint, Arch, Termux and Windows workflows with compatible disposable runners;
other existing support claims are not silently withdrawn. No runner means an
unverified workflow, not a pass.

Recheck Gate C using the failure/ownership cases in the existing research and
Gate D using measured effort, not LOC alone. Continue only if the reduced
surface preserves a useful policy/safety advantage and fits the agreed budget.
If it cannot, document migration to existing managers and archive the independent
product. Do not expand capabilities to justify continuation. A maintenance budget
and support-matrix retirement require explicit owner approval before enforcement.

## First delivery

Remove the legacy `update` branch and its legacy-only presentation. Verify the
migration and rejection paths, and exercise full/profile update, frozen install,
idempotency and removal using the existing mise/Aqua adapter with an isolated
command double. That test verifies depengine's delegation and bookkeeping only;
real upstream registry, signature, artifact and platform verification remain open.

## Second delivery: isolate the remaining legacy writer

A regenerated v2 envelope no longer carries non-authoritative v1 `ToolPin`
rows. Existing v2 files remain readable, and ordinary install does not rewrite
them. Full and profile updates preserve the authoritative projection and its
integrity carry-forward rules, not opaque legacy fields. The `--prune` flag now
reports obsolete names rather than choosing a separate persistence policy.
`MergeLegacyV1` refuses every non-v1 input; the legacy writer cannot construct a
hybrid v2 document.

The remaining writer cannot be replaced by simply projecting the current
candidate into `depengine.lock`. `plan.LockDocument.Validate` requires one
entry per logical tool, `EntryForPlan` binds the selected candidate, and frozen
validation requires install-closure coverage. A lazy install can safely reach
several candidates for a tool, and `--only`/`--profile` or a failed run may never
reach other tools. Publishing such a document as a normal v2 lock would either
prevent safe fallback or misrepresent completeness. Eager `update` inside
`install` would also change selection and availability semantics.

For the reduction trial, prefer **one authoritative project-lock writer** over
adding a second projection format, draft flag, candidate cache or sidecar
ledger. The proposed end-state is explicit `update` for reproducibility and a
separate non-frozen policy execution contract for installs without a lock. The
latter would preserve existing pre-effect and recovery barriers, but must not
claim the cross-run pinning guarantees of v1. Before switching, determine
whether unlocked installs must persist resolved identity in the existing local
state, whether mutable selectors must require an explicit lock, and how tracked
versions are protected from unintended replacement. Exercise safe fallback,
interrupted hooks/installers, repeated installs, catalog identity changes,
partial selections and concurrent writes. Do not expand the state format or
remove the v1 writer until those contracts are agreed and demonstrated.

This delivery narrows the legacy boundary but does not retire install bootstrap
or change frozen compatibility. The unresolved product trade-off is whether
automatic shared pins on unlocked installs justify their maintenance cost.


## Third delivery: explicit lock generation

Adopt the policy/reproducibility separation for the reduction trial. `update`
is the only CLI writer of project lockfiles. `install` without a lock reaches
candidates lazily and executes their resolved intent without publishing shared
pins. Existing v1 locks apply their available pins read-only. Invalid existing
locks and catalog digest mismatches fail closed. Existing v2/frozen replay is
unchanged. A transaction sidecar still serializes install with update.

This deliberately retires automatic cross-run pinning for unlocked installs;
unversioned registry requests may be resolved by the selected manager instead
of a separate pre-effect version query. Existing local mutation markers,
source rollback and recovery fences remain in use. No new state or lock format
is introduced. Non-frozen installs without a current v2 lock refuse implicit
replacement of drifted targets; missing targets may be installed under current
policy. Explicit update and upgrade are the replacement workflow. Frozen v1
inputs remain supported for the documented compatibility window, which is not
yet scheduled. The old v1 resolver/merge helpers have no CLI callers.

Disposable command-double tests validate the policy path, not upstream manager
integrity or the real Mint stress matrix. Do not claim full reproducibility of
unlocked installs or expand support on this basis.


## Fourth delivery: remove obsolete v1 resolution and merge

The unused eager resolver, merge helper and associated transient fields have
been removed. V1 is a read/application compatibility boundary; tests use
explicit historical pins and verify the existing hash encodings. The v2
resolver and policy executor remain unchanged. The declarative engine
(including native package overrides, method preferences, conditions and safe
fallback) remains the product boundary: mise/Aqua is a preferred delegate
for portable tools and runtimes, not a replacement for native-manager policy.

The reader retirement still requires a designated incompatible release and
a documented deprecation window. Real disposable-host validation remains
open.

## Fifth delivery: qualify the delegated distribution path

An explicit mise backend requires the mise executable, even when asdf is
available for ordinary plugins. Reject an unavailable backend during plan
resolution, before effects, so policy can reach a native alternative. A CLI
regression covers unlocked install, v2 update and frozen replay through pacman
with a package override, without invoking asdf or publishing a lock during
install. Aqua scaffolding accepts `aqua:owner/repo/tool` as well as the existing
`aqua:owner/repo` form, preserving the canonical subtool identifier.

Do not replace the three remaining direct distribution recipes by inference:

- kubectl: the [Aqua registry entry](https://github.com/aquaproj/aqua-registry/tree/main/pkgs/kubernetes/kubernetes/kubectl)
  describes the raw release binary and upstream verification. This is the first
  candidate for a parity trial; the current recipe pins literal SHA-256 values.
- Go: the [mise Go core backend](https://mise.jdx.dev/lang/go.html) supports
  publisher checksum verification. It is distinct from the `go:` backend for
  installing Go CLI tools, and plain asdf declarations may select asdf first.
- Neovim: the [Aqua registry entry](https://github.com/aquaproj/aqua-registry/tree/main/pkgs/neovim/neovim)
  includes release archives, but the current direct recipe also implements an
  AppImage and desktop integration contract. Checksum coverage varies by version.

Mise verification depends on registry metadata, manager version and settings.
The existing versioned delegation is not a pin of the registry or artifact
bytes (see [mise lock](https://mise.jdx.dev/cli/lock.html)). A parity trial must
not be presented as proving that stronger contract. Preserve the shipped recipes
until the owner accepts the changed reproducibility and activation boundaries.

### Disposable kubectl pilot (pending real execution)

Use an isolated Linux amd64 host with no existing tool installation or project
state, a recorded mise version, default verification enabled, and an explicit
schema outside any mise configuration tree:

```toml
schema_version = 1
[tools.kubectl]
method_only = ["asdf"]
asdf = { pkg = "kubernetes/kubernetes/kubectl", backend = "aqua", version = "1.37.2" }
```

1. Run `depengine update --schema schema.toml --no-manifest`. Inspect the
   selected package, source and version in the v2 lock; save a copy of the lock.
2. Run `depengine install --schema schema.toml --no-manifest --no-catalog --frozen-lockfile`
   twice. Check the tracked state and `mise ls aqua:kubernetes/kubernetes/kubectl --installed --json`.
3. Locate the binary with `mise which kubectl --tool aqua:kubernetes/kubernetes/kubectl@1.37.2`.
   Compare its SHA-256 with the Linux amd64 literal in `recipes/kubectl.toml`,
   run the binary directly with `version --client`, and record verification
   diagnostics and the effective registry identity. A mismatch or an
   unavailable release is a failed trial, not a reason to disable verification.
4. Run `depengine remove kubectl --schema schema.toml`. Verify the installed
   version is absent, state is released, the project lock is unchanged and no
   global activation configuration was written. Do not use a probe that may
   automatically install a missing version.
5. Repeat for other supported direct-recipe platforms before proposing a
   catalog migration. Test the pre-effect failure and indeterminate-effect
   barriers; never permit fallback after an uncertain mutation.

The command-double tests do not establish upstream integrity or platform parity.
No direct distribution backend or recipe is removed in this delivery.

### Lifecycle evidence (2026-11-29)

The incoming `dev-notes` evidence records a real kubectl pilot on Linux Mint
22.3 x86_64 at `07ce0d1`, with mise 2026.11.14 and isolated writable HOME/XDG
roots in Bubblewrap. Full update, frozen install, idempotent replay, real mise
inventory and removal passed. kubectl 1.37.2 executed and its binary SHA-256
matched the direct recipe's Linux amd64 literal
`c04487523e7aa7d1493f7808174c899db93d7a9cf57531420cd76b9bd415f8f4`.
The lock was unchanged and inventory empty after removal. This is one
platform and one release, not artifact or registry pinning parity. The mise
release checksum was checked via HTTPS, not publisher signature. The
incoming Mint evidence also records a real HTTP fallback when mise was absent,
including frozen replay and removal. See `dev-notes:assets/voyage-mint-2026-11-29/`
and `dev-notes:assets/voyage-real-fallback-2026-11-29/` (incoming working tree).
These prior runs were not repeated in this session.

A new [real npm recovery probe](../../tests/platform/npm-recovery.py) at the
same code baseline passed all 16 checks on a Debian 13 (trixie) x86_64 sandbox,
Go 1.27.4, Node 22.16.0 and npm 10.9.2. The fixture uses a local registry with
an integrity-checked tarball, isolated npm prefix/cache and separate XDG roots.
Both npm and HTTP are initially eligible. The first unlocked install invokes
real npm; its postinstall reads the persisted attempt, writes a marker and
exits 42. Depengine exits 1 without a tracked tool or project lock. Retry exits
3 with the same state and no repeated effect or HTTP fallback. npm removed its
own failed package; the external marker survived. After inspecting inventory,
repairing the known effect and explicitly forgetting the attempt, installation
and idempotent replay succeed. `update` generates a v2 exact npm identity;
frozen replay and removal leave the lock unchanged. No HTTP fallback executes.

This adds validation of the changed unlocked policy boundary, not a new
adapter, state format, lock format or support claim. It is not a process-crash
probe, a real native-manager recovery, a repeat on Mint, or upstream mise/Aqua
verification. The Debian sandbox had no disposable Mint VM or mise binary;
no external network or system package mutation was needed. Keep the three
shipped direct distribution recipes, Gate D and the reader deprecation gate
unchanged. The maintenance trial and remaining platform checks stay open.

### Abrupt CLI termination (2026-11-29)

The same npm probe now supports `--interrupt` and passed 22 checks on Debian
13 x86_64, Go 1.27.4, Node 22.16.0 and npm 10.9.2 (code baseline `07ce0d1`
plus recovery guidance changes). A real postinstall checks the durable entry,
writes an external marker and pauses at a file barrier. SIGKILL targets only
depengine; npm and the hook survive. Retry exits 3 with identical state, one
external effect, no lock and no HTTP fallback. The orphaned manager then
finishes with the package in real npm inventory. A second retry still exits 3
without adopting it. After the isolated process session is quiescent, manual
npm removal, marker repair and explicit `forget` allow the full lifecycle,
including frozen replay/removal with an unchanged lock. The original failure
mode was rerun and passed all 16 checks.

This confirms the ordinary-install fence across abrupt CLI death, even when the
manager later succeeds. It also exposes a recovery prerequisite: depengine's
mutation locks do not establish that orphaned installers have stopped. Install,
why, audit and forget help now tell operators to ensure the previous installer
and its descendants have stopped before inspecting, repairing and forgetting.
This is guidance, not automatic detection or containment of orphaned processes.
Do not infer cross-state serialization, power-loss durability, Windows, Termux,
Mint native-manager or mise recovery from this probe. No new adapter or state
format; the scope freeze and maintenance trial remain unchanged.

### Close the destructive-command bypass (2026-11-29)

At `07ce0d1` plus the incoming recovery work, regression tests reproduced
`remove` and `remove --all --force` returning success and `undo` reaching the
removal path while an ordinary install attempt for another tool was pending.
Both commands now reuse the executor's attempt check under their existing
mutation and state locks. Exit 3 preserves the entire state and all tracked
installations; read-only removal previews and snapshot listing still work.
Unknown effects are not bounded by logical tool name. The check applies to the
current state root only, does not detect orphaned processes and does not extend
to other journal types or the global claim ledger.

The extended npm probe on Debian 13.3 x86_64 (Go 1.27.4, Node 22.16.0, npm
10.9.2) passed 22 failure-mode checks and 28 interruption-mode checks. An
independent checksum-pinned HTTP tool was installed before the npm attempt.
While the attempt remained unresolved, all three destructive CLI invocations
refused (exit 3), preserving the HTTP bytes and state; previews and listing
succeeded. In the interruption mode, npm's postinstall was still running.
After quiescence, inspection, repair and `forget`, the original lifecycle
passed and `undo` removed the HTTP tool while preserving the v2 lock. Logs:
`dev-notes:assets/npm-recovery-fence-2026-11-29/`. Full `go test -race ./...`,
`go vet ./...`, and `go build -o /tmp/depengine-validated .` passed. These are
Linux loopback probes, not evidence for real Mint native-manager recovery or
other platforms. The scope decision and Gate D remain unchanged.
