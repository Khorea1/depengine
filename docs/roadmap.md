# Roadmap

**Product convergence decision 051 (2026-11-30):** Continue independently,
reduce the product around declarative policy and conservative execution, and
prefer optional mise/Aqua delegation where verified. Align dotfiles first;
then reduce distribution and lifecycle scope through compatible transitions.
The global claim ledger is cancelled, not merely gated. Lock v2 remains
optional and frozen in scope. See [decision 051](research/2026-11-30-product-convergence-051.md).
Historical entries below describe the decisions and evidence at their dates.

**Convergence stabilization (2026-12-01):** The planning policy — selective
roots, transitive `requires`, `method_prefer` fallback and `method_only` — now
runs in the Arch and Debian cross-platform suites and on the Termux rootfs,
where a permanent service syncs the `pkg` index first. The Termux native
lifecycle was re-run in the current tree. This is planning validation, not
installation success on every host: the fixture's HTTP candidate is never
fetched and its preferred `snap` candidate must be absent. The new
[platform matrix](platform-matrix.md) separates priority from evidence and
records the remaining gaps: Windows CI covers Chocolatey but not winget, Scoop
or MSI; Termux is an x86_64 rootfs, not the Android sandbox; and the external
dotfiles workflows were not re-exercised in this workspace. No platform support
is withdrawn, the lock v1 compatibility window remains unstarted (see
`dep-vz3.5`), and the post-convergence maintenance window is still not
measured.

**Recovery diagnostics (2026-11-29):** `audit` reports all persisted ordinary,
replacement and preparation recovery boundaries as errors, including tools
outside the requested schema. `why` defers candidate selection and reports the
ordered recovery boundaries without probing candidates. Guidance preserves WAL
evidence and points to the first boundary before new installation work. This
is a diagnostic improvement, not new recovery or cross-state guarantees.

**Recovery fence for destructive commands (2026-11-29):** `remove` and
`undo` now refuse to mutate the current state root while any ordinary install
attempt is unresolved, including a different logical tool. The same recovery
diagnostic as `install` is used; `remove --dry-run` and `undo --list` remain
available. Real npm failure and SIGKILL probes passed 22 and 28 checks,
respectively, with an independent HTTP installation preserved until explicit
recovery. No cross-state fence, new format or expanded support claim. See
[decision 050](research/2026-11-29-product-scope-050.md).

**Abrupt CLI termination (2026-11-29):** Real npm recovery passes 22 checks
with SIGKILL of depengine while a postinstall is still active. Retry refuses
both while the orphaned installer runs and after npm reports the package
present. Recovery requires quiescence, manual inspection/repair and `forget`;
CLI diagnostics now say so. This is not automatic orphan detection or a proof
of global serialization. See [decision 050](research/2026-11-29-product-scope-050.md).

**Policy lifecycle evidence (2026-11-29):** A real npm 10.9.2 loopback
registry probe on Debian 13 passes 16 checks: a failed postinstall leaves an
unresolved attempt without a lock, retry refuses without fallback, explicit
repair/forget permits success, and update/frozen replay/removal preserve the
v2 lock. Incoming Mint logs also establish the one-platform kubectl pilot and
real HTTP fallback. No recipe migration or expanded support claim; see
[decision 050](research/2026-11-29-product-scope-050.md).

**Scope decision 050 (2026-11-29):** Reduce and recompose incrementally;
retain the policy and conservative safety core, prefer existing external
managers, freeze catalog/adapter growth and defer the universal claim ledger.
Both v1 CLI writers are retired: `update` alone writes project locks. Gate D remains unmet;
see [decision 050](research/2026-11-29-product-scope-050.md).

**Declared package-database families, delivery 049 (2026-11-28):** The
cross-state registry compared the declared method kind, so a package recorded
as `aur` was invisible to a `native` pacman operation on the same host and the
reverse; the same held for the dedicated `deb` method against a dpkg-based
native manager. The registry now compares declared kinds that mutate one
physical database (`internal/native.PackageDatabaseKinds`), including explicit
manager kinds such as `pacman`, `apt` and `winget`, used by install, upgrade,
native batch, `why`, `remove` and `undo`. A kind whose database cannot
be named keeps its own namespace, and different databases remain unknown
overlap, never proven isolation. Per-user/per-config-home scope, cross-kind
language managers and the ADR-010 claim ledger stay open.

**Undo ownership isolation, delivery 048 (2026-11-27):** `undo` compared only
the last-writer `SchemaPath` with the snapshot, so when schema A snapshotted,
schema B added a tool, and A then wrote state again, A's `undo` removed B's
record and could uninstall B's package. Undo now splits additions by the
per-tool `owner_schema_path`: records owned by another schema are preserved
with a warning and reported as `preserved` in JSON, while unowned legacy
records keep the old behavior and a snapshot without schema identity falls
back to the current last writer. This
closes one cross-project destructive path; the global claim ledger, upgrade
isolation within one state root, and undo invoked from a different project
still require the ADR-010 ledger. See `dep-xfg` and `dep-vd0`.

**Diverse native managers and OpenWrt's apk split, delivery 047 (2026-11-27):**
The integration matrix now runs real lifecycles for OpenWrt 24.10 (opkg),
OpenWrt 25.12 (apk), Void musl (xbps), openSUSE Tumbleweed (zypper), and a
no-manager BusyBox rootfs. The new environments exposed four real defects:
OpenWrt 25.12 was still resolved as opkg; `opkg status` exits 0 for an absent
package and produced a false present; Void skipped the first install because
its repository index was not synced before the availability probe and its
logical name `xbps` is not an executable; and a host with no manager was
reported as available by `why`/dry-run. Fixes: version-split `openwrt` clan
with opkg/openwrt family aliases, a structured opkg observer, `NeedsSync` plus
`xbps-install -S` for Void, `Manager.Executable`/`Binary()`, and availability
that requires the manager binary on PATH. Limits: amd64 roots, one package,
no OpenWrt in-place opkg-to-apk upgrade, no procd/overlayfs, rolling openSUSE
tag. The freeze and ADR-010 gate remain. See
[research 047](research/2026-11-27-native-environments-047.md).

**Termux native lifecycle in the Termux rootfs image, delivery 046
(2026-11-27):** The integration compose suite now runs the shared native
lifecycle harness against real Termux `pkg` in `termux/termux-docker`, built
from a static depengine. Detection reports `termux` (high, android), the
manager resolves to `pkg`, and validate/install/live check/status/idempotent
reinstall/remove/absence all pass on `figlet`. The image has no `/tmp`, strips
environment variables through its uid-1000 entrypoint, and lacks glibc, so the
service uses `$TMPDIR`, inline exports and `CGO_ENABLED=0`. This is an x86_64
rootfs, not the Android app sandbox: SELinux, real-device exec rules and the
interactive APK handoff stay with the Android job, and `dep-1xv` cross-state
namespaces remain unverified. See
[research 046](research/2026-11-27-termux-docker-native-046.md).

**Gate D maintenance measurement, investigation 045 (2026-11-27):** The last
unmeasured viability gate now has fixed baselines instead of an assertion.
Against metapac 0.10.3 (`a2261bc`) at depengine `698ffab`, depengine maintains
12.4x the production lines, about 2,170x the test lines and 1.6x the
manager-backend lines while covering more managers, with roughly 67x the
production adapter churn of the mature alternative in the same window. Per-manager parser cost is
close and multi-host intent can be leaner in depengine's schema, but the
state/lock/recovery layer dominates. Gate D is **not met**, so the freeze and
ADR-010 gate stay; the evidence now supports narrowing to a thin
partial-failure/ownership layer or archiving the independent product, and that
choice is a scope decision. LOC and commits are proxies, and the window
compares initial construction with a mature steady state. See
[research 045](research/2026-11-27-gate-d-maintenance-045.md).

**Selector union and inspect-first remediation, delivery 044 (2026-11-27):**
`--profile` now accepts the comma-separated list its help advertised, matching
a tool when any listed tag matches and rejecting an unknown tag or an
all-separator value with exit 2. `audit` no longer sends a missing tool straight
to `install`: it names `why` first, so an install forgotten after a failed
maintainer script is seen as present-but-unresolved before the retry that would
refuse. Status/audit still reconcile tracked state only; `why` remains the
live host view.

**Surviving partial install on real apt/dpkg, delivery 042 (2026-11-27):** Gate
C's surviving-partial-install branch now has a real non-npm backend. A
[disposable Debian probe](research/2026-11-27-gatec-apt-partial-042.md) packs
a package whose `postinst` records an attempt and exits 42, leaving dpkg at
`iF install ok half-configured`. depengine fails with an unknown outcome,
records the attempt, and refuses the retry (exit 3) without re-running the
maintainer script; metapac 0.10.3's second `sync` reports "nothing to
install" and exits 0 on the same residue, and its `clean` removes the package
together with image packages it never installed; plain apt re-runs the
postinst. The probe also exposed that after `forget` depengine refused with a
bare `package status is incomplete or unsupported`; dpkg observation now names
the state and the repair commands. One fixture, one image, root and no
successful-repair scenario; Gate D still counts against depengine, so the
feature freeze and ADR-010 gate remain.

**Pinned archive provenance, delivery 041 (2026-11-27):** Presence can no longer
stand in for a pinned HTTP/GitHub archive's identity. A tracked archive whose
recorded checksum is missing or unresolved is refused instead of relabeled; an
external payload with declared entrypoints is not adopted; a pinned archive
without entrypoints is a terminal declaration error before any download, and
its observation is `unknown` rather than `present`. `why` reports the same
refusals as `artifact_provenance_conflict`, and lock resolution reports the
declaration defect as `invalid_declaration`. Hermetic regressions cover both
transports and every refusal shape; see [research 041](research/2026-11-27-pinned-archive-provenance-041.md).
This does not verify extracted bytes, unpinned recipes, or cross-root ownership.

**Cross-root host lock, delivery 043 (2026-11-27):** Mutating CLI commands now
acquire `host.mutations.lock` in the per-user config directory before the
legacy temp-root lock, so roots with different `TMPDIR` values and different
state roots serialize and cannot race registry publication. The legacy temp
lock is retained, so a new client still waits for an older temp-only client
that shares `TMPDIR`; when the config namespace is unavailable, coordination
degrades to the temp/state namespaces with a logged warning instead of
failing. Remaining `dep-1xv` scope: different config namespaces, a legacy
client with a different `TMPDIR`, a global claims protocol, and Termux/Windows
runtime validation. See the
[state model](design/state-model.md#cross-state-coordination-is-best-effort-not-ownership).

**Real dnf and apk lifecycles, delivery 040 (2026-11-27):** The native
lifecycle harness now runs against real Fedora dnf5 5.4.3.0 and Alpine apk
3.0.6 in the integration compose suite (`fedora-native`, `alpine-native`), not
only as a dry-run. Each container validates the fixture, installs `tree`
through depengine, verifies it with `--live`, reads `status`, reinstalls
idempotently, removes it, and confirms depengine observes it absent afterwards;
both services exit 0. Limits: one package, root, clean container, and no
pin/source/`when`/batch/cross-state scenario; Windows/Termux remain unverified.
Freeze and ADR-010 gate remain.

**Real apt lifecycle on Debian, delivery 039 (2026-11-26):** The same
lifecycle from 038 repeated with real apt/dpkg in a disposable bookworm
container: clan detection, index sync, install, dpkg inventory, `status`,
`audit`, idempotent re-install, removal and the ineligible-package skip all
passed (12/12), with state tracking and releasing the real host. Limits: one
package, root, clean database, and no pin/source/`when`/batch/cross-state
scenario; Fedora/Alpine/Windows/Termux remain unverified. Freeze and ADR-010
gate remain.

**Real pacman lifecycle on Arch, delivery 038 (2026-11-26):** The native
release gate had only controlled-adapter evidence. A
[disposable Arch container probe](research/2026-11-26-native-arch-038.md)
exercised real pacman: clan detection, `why`, install, inventory, `status`,
`audit`, idempotent re-install and removal all passed (12/12), with state
matching pacman after install and removal. A declared package absent from the
repository is a documented skip (exit 0, no track, reason shown), not a
fabricated success; changing that would be a contract decision, not a fix.
Limits: one package, one manager, root, no pin/source/`when`/batch/cross-state
scenario, and no Debian/Windows/Termux run. Feature freeze and ADR-010 gate
remain.

**`why` mirrors the installer-entry block, delivery 037 (2026-11-26):** `why`
is the inspection command, but it still reported candidates as
`would_install` while a durable installer entry made `install` refuse before
candidate evaluation. Both `why` and `why --all` now report every candidate as
`failed` with `install_attempt_unresolved`, naming the blocked method, start
time and the `forget` release. A hermetic app regression covers the JSON
contract (no selected candidate, stable reason code, release command). The
freeze and ADR-010 gate stay; native/Windows/Arch/Termux evidence and Gate D
remain open.

**Before-hook install boundary, delivery 036 (2026-11-26):** 021 recorded that
the durable installer-entry marker covered the ordinary adapter entry, while
pre-hooks still required their own gate, and 035 showed what an unknown-effect
retry costs. Ordinary state-tracked installs (no preparation journal) now
persist the same boundary before the first before-install hook that will run,
so a hook that mutates and then fails leaves an unresolved attempt instead of
silently re-running on the next install. After any before-hook has run, a later
failure in that candidate, including a failed prerequisite, is terminal rather
than a fallback that could run another method's hook. Before-upgrade hooks now
get the same marker, and the replacement WAL adopts it atomically when created,
so recovery cannot be blocked by the boundary it is resolving. Source/
preparation journals and native batching keep their own boundaries.
Hermetic regressions cover failure, refusal on retry, successful release, and
the no-fallback-after-hook case; a [real CLI probe](research/2026-11-26-prehook-install-boundary-036.md)
passed 11/11 with a real failing hook (attempt persisted, `audit` remediation
coherent, retry exited 3 without re-running the hook, `forget` then re-ran it
exactly once more) while npm mutation stayed shadowed. A [real npm probe](research/2026-11-26-prehook-install-boundary-036.md)
then passed 12/12 with a successful hook followed by a real failing install:
retry exited 3 without re-running either, and `forget` authorized exactly one
more run of each. Native managers, Windows/Arch/Termux and real upgrades remain
release gates; the freeze and ADR-010 gate stay.

**Partial-failure comparison and audit coherence, delivery 035 (2026-11-26):**
The 033 review left Gate C's mutate-then-fail branch unmeasured. A
[same-fixture comparison](research/2026-11-26-partial-failure-comparison-035.md)
against metapac 0.10.3 with real npm 9.2.0 in a disposable container shows
both tools failing the install and leaving the external postinstall effect
(npm removes its own package entry), but only depengine records the unknown
outcome and refuses the retry without invoking the installer again; metapac's
second `sync` re-ran the postinstall, doubling the external effect, and its
`unmanaged`/`clean` reported nothing to resolve. `forget` is confirmed as the
explicit authorization to retry, recording a new attempt. The same probe
exposed a contradiction in `audit`: it told the operator to install a tool
whose unresolved attempt blocks install, and printed `npm/npm` when method and
kind are equal. Both diagnostics are corrected, with a hermetic regression.
The scoped Gate D count is recorded honestly as **not** in depengine's favor
(larger source and per-tool configuration than metapac), so the feature freeze,
ADR-010 gate and viability decision stay in force. Next evidence: a manager
that leaves its own package entry behind, and a real non-npm backend.

**Recovery observability, delivery 034 (2026-11-23):** The 033 probe showed an
interrupted installer leaving a durable attempt that blocks the next install,
while `status` and `audit` reported the tool as merely missing. `audit` now
reports `E_INSTALL_ATTEMPT_UNRESOLVED` (error) with the recorded method, start
time and the explicit `forget` remediation, so the blocked state is visible
before an operator retries. `status` output is unchanged. Covered by a hermetic
audit regression; the real-kill container probe remains the end-to-end evidence.

**Comparative evidence 033 (2026-11-23):** The viability review's first real
comparative experiment ran metapac 0.10.3 against real npm and pipx in
disposable containers alongside depengine at `408035e`. [Research 033](research/2026-11-23-alternative-lifecycle-033.md)
found reproducible differences: depengine reports an external installation as
observed and refuses to remove it while metapac's `clean` removes an undeclared
package it never installed; a same-tool preference change is refused instead of
creating a second manager copy; and one unchanged schema selected npm or pipx
according to availability, while metapac's per-backend declarations installed
both. It also found counter-evidence: two logical tools using different kinds
for the same package name still install two copies in depengine, the documented
cross-kind `unknown`. A killed npm postinstall also showed depengine refusing
retry until inspection and `forget`, while metapac retried successfully because
npm 9 removed its staging entry. Gate C is therefore only partly measured and
Gate D (maintenance cost) is unmeasured, so the feature freeze, ADR-010 gate
and viability decision stay in force. Next evidence work: a manager that mutates
then reports failure, then a scoped maintenance count.

**Cross-state version fail-closed, delivery 032 (2026-11-23):** Delivery 031
only refused a cross-root replacement when both roots recorded a different
*concrete* version, so an unversioned install, a `latest` selector, or an
unknown tracked version silently passed and could change a package another live
state root depends on. Install/upgrade now refuse whenever equality cannot be
proven: equal concrete versions still share, while missing or channel versions
on either side are reported as an unproven conflict naming both roots, the
owner schema and the tracked version. Native batch planning defers such a
candidate to the serial refusal instead of mutating it in the shared batch
command. The removal path is unchanged and still
refuses on any tracked resource. Read-only registry queries (`remove
--dry-run`, cross-root checks) also no longer create the per-user config
directory; only a real state publish writes the registry. `why` reports the same refusal as `cross_state_conflict`
rather than presenting the candidate as runnable. Hermetic state and
executor regressions cover all three refusal shapes, the batch deferral, the
`why` parity and the read-only no-write guarantee. [ADR-010](design/adr-010-global-resource-effects-and-claims.md#amended-decisions-2026-11-23)
records the decision: unknown is not equal. Re-running the real two-root npm
probes against this binary remains pending.

**Cross-state removal refusal, delivery 030 (2026-11-23):** Two independent
`XDG_STATE_HOME` roots could still delete each other's packages (024). Each
successful state write now publishes a per-user registry entry (schema, tracked
kind/package); removal refuses when another live root still tracks the same
declared resource, after re-reading that root's state file. An unreadable
registry warns instead of pretending the roots are disjoint, and abandoned
entries are ignored. A [real npm two-root probe](research/2026-11-23-cross-state-refusal-030.md)
passed 32/32 checks: refusal in dry-run and real removal, package preserved,
release only after the other root's explicit `forget`, and the 023 shared-state
control unchanged. Limits: the registry is per OS user and per `XDG_CONFIG_HOME` (alternate
config homes are invisible), matches only kind plus package, and assumes the
CLI's host mutation lock. Install/upgrade now refuse replacing a package
another live root tracks at a different concrete version, confirmed by a
[real npm two-version probe](research/2026-11-23-cross-state-install-031.md)
(23/23) while equal or unknown versions keep working. The durable ADR-010
ledger is still gated.

**Owner-schema provenance, delivery 029 (2026-11-23):** Tracking records now
store the schema file that created them, written only by a real install or
commit. `remove --all --schema` releases only that schema's records and reports
what it preserved; an explicit removal under a schema refuses another schema's
record unless the current schema declares the tool; host-scoped removal without
`--schema` is unchanged. Legacy records load unassigned and keep prior behavior.
This is provenance for shared-state bulk scoping, not physical ownership: the
independent-`XDG_STATE_HOME` hazard, cross-kind overlap and the ADR-010 claim
ledger remain open. [ADR-010](design/adr-010-global-resource-effects-and-claims.md#amended-decisions-2026-11-23)
now records the settled decisions (project identity as provenance, scoped bulk
removal, unknown cross-kind overlap, lock order) and the acceptance criteria the
cross-root registry must meet. See
[state model](design/state-model.md#owner-schema-provenance-scopes-destructive-bulk-operations).

**HTTP artifact provenance, delivery 028 (2026-11-23):** A satisfied HTTP/GitHub
archive installation is no longer relabeled with a different pinned artifact.
Archive payload presence proves neither which bytes were extracted nor which
archive produced them, so when the tracked record shows depengine owns the
archive payload and its pinned checksum differs from the selected candidate,
install fails naming both artifacts and leaves state untouched. Unchanged
checksums remain idempotent and raw files keep byte verification. This is a
refusal to falsify provenance, not installed-byte identity: unpinned recipes,
PATH-only archives, the status view and cross-root ownership stay open under
`dep-fv6` and ADR-010. [Evidence](research/2026-11-23-http-artifact-provenance-028.md).

**Rust toolchains, delivery 027 (2026-11-23):** Rust now has a first-class
`rustup` method alongside `cargo`: `pkg` is the toolchain selector (`stable`,
`nightly`, a dated nightly, or an exact release) with an optional install-time
`profile`. Observation matches only the declared selector plus an optional host
triple, so a dated nightly never satisfies a bare `nightly`, and removal
uninstalls exactly that toolchain. Install passes `--no-self-update` so a
toolchain install never mutates rustup itself. [Real isolated probe](research/2026-11-23-rust-toolchain-027.md)
passed 29/29 checks against rustup 1.29.3, with the host's toolchains unchanged.
Components/targets and channel locking remain open: component/target drift is
not observable yet, and `stable`/`beta`/`nightly` record no resolved release.
This is a recorded Rust-focused exception to the new-feature freeze, not a
general backend expansion.

**Shared declared target on install, delivery 025 (2026-11-23):** The 023 guard covered
removal, dry-run, undo and upgrade discovery, but install still reached the
replacement path when another tracked tool recorded the same method kind and
`pkg`, failing with a misleading diagnostic instead of naming the conflict.
`install`/`upgrade` now refuse the mutating transition with
`shared_declared_target` before sources, hooks or installer commands, a native
batch candidate with the same collision falls back to that serial refusal, and
`why` reports the same class rather than presenting the candidate as runnable.
An already-satisfied target stays `already installed` because it mutates
nothing. Hermetic fake-adapter tests cover install, native batch, and `why`;
[the real npm probe](research/2026-11-23-shared-target-install-025.md) passed
25/25 assertions in two isolated runs, preserving the managed version, then
requiring an explicit operator removal before the alias could install.
This is still declared kind plus package string only: cross-manager aliases,
alternate package names, PATH collisions, legacy records without package
metadata, and independent state roots remain unproven, not disjoint.
[Delivery 026](research/2026-11-23-shared-target-install-026.md) repeated the
scenario with real pipx against a local PEP 503 index: 25/25 assertions in two
runs, no `pipx install|uninstall|upgrade` attempted during the refusal. A
baseline binary from `HEAD` failed only the three diagnostic checks and left the
venv unchanged, so 025 is a diagnostic/defense-in-depth change, not a
reproduction of a destructive mutation. Both binaries were then re-run against
the earlier real-npm probes with no behavioral drift: 022 external ownership
30/30, 023 shared alias removal 21/21, and 024 cross-state 30/30 with the hazard
still reproduced and the one-state control still blocking. The 022–024 harnesses
needed one npm 11+ compatibility fix (`pack --json` now returns a name-keyed
object); recorded results are unchanged. The ADR-010 gate and new-feature
freeze remain.

**Cross-state ownership gate 024 (2026-11-22):** Real npm experiment with two
independent `XDG_STATE_HOME` directories sharing one npm prefix reproduced a
safety gap: removal from state A deletes a package still observed by state B.
Two different schemas in **one common state root** correctly trigger the 023
guard. A shared host mutation lock serializes writes but is not a durable
resource-claim ledger. [Reproducible evidence](research/2026-11-22-cross-state-ownership-024.md).
No production change in 024. Next: design and test ADR-010 global-interest
coordination before applying a change; preserve new-feature freeze.


**Shared package identity gate 023 (2026-11-22):** Two distinct logical tools
can track the same physical npm package. On 022, removing the managed entry
silently removed that package despite an externally observed alias. Delivery
023 rejects declared same-kind/same-`pkg` collisions in remove, dry-run, undo,
and upgrade. [Real npm collision probe](research/2026-11-22-shared-physical-package-023.md)
passes 21/21 assertions after the repair; cross-manager aliases and physical
resource ownership remain unresolved. New-feature freeze remains.


**External ownership gate 022 (2026-11-22):** A real npm package installed
outside depengine was formerly persisted as an ordinary tracked installation
when `install` found it already satisfied, making later removal eligible.
Delivery 022 stores `observed_only` for newly seen external installations,
reports that distinction via `status` and `audit`, and blocks remove, undo,
upgrade, and implicit repair. [Reproducible real-npm evidence](research/2026-11-22-external-ownership-022.md)
passed 30/30 assertions in two isolated runs. This does not retroactively
establish the origins of legacy unmarked state, nor prove cross-schema shared
resource safety. New-feature freeze remains.

**Real interruption gate 021 (2026-11-22):** A real npm `postinstall`
was interrupted by `SIGKILL` after recording an external side effect. On the
020 baseline npm already listed the package, so the next install silently
accepted it as completed despite the unfinished hook. Delivery 021 adds a
durable ordinary-install entry marker and blocks automatic adoption or retry
until inspection and explicit `forget`, with state commit and marker release
in one atomic save. The [021 real interruption proof](research/2026-11-22-process-interruption-021.md)
passed 20/20 assertions. Scope is ordinary schema-tracked installer entry;
source/replacement journals, pre-hooks, native batch and other platforms
still require their own gates. Feature freeze remains.


**Product direction (decision 014, 2026-11-22):** Continue depengine as an independent policy-first manager-of-managers, not a new universal installer. See [product decision 014](research/2026-11-22-product-direction-014.md). The viability/positioning review is sufficient to direct correctness work; alternative availability does not justify abandoning a differentiated workflow. **Freeze on new features, recipes and backend expansion remains** until phase-aware fallback, implicit-duplicate prevention, and version obligations are verified in the required environments. Controlled fixes landed in 015–017 (the 017 tool-wide version requirement is opt-in); real-manager integration remains a release gate.

**Real-manager gate 018 (2026-11-22):** A Linux probe using real npm and
an isolated loopback registry uncovered and repaired a v1 `latest`-pin conflict
with tool-wide exact versions from 017, as well as native index synchronization
before capability rejection. The reproducible [018 real-npm evidence](research/2026-11-22-real-npm-integration-018.md)
passed 21 checks for npm installation/removal, version drift, method change,
and terminal npm failure. **Only npm actually installed/removed software.**
Real native-manager installs, partial-mutation failures, Arch/Termux/Windows
and pipx installation remain release gates; the feature freeze remains.

**Real two-manager gate 020 (2026-11-22):** The
[020 real npm+pipx acceptance](research/2026-11-22-real-two-manager-020.md)
installed and removed disposable packages with **both** real managers, verifying
bidirectional preference-conflict diagnostics, exact version/inventory,
tracked method identity, executable entrypoints, and cleared state. Two fresh
runs each passed 41/41 checks. This is not a test of shared physical resources,
implicit migration, crash recovery, or native-manager mutation. Feature freeze
and independent native/host release gates remain.

**Real partial-effect gate 019 (2026-11-22):** The
[real npm postinstall failure probe](research/2026-11-22-real-postinstall-failure-019.md)
executed npm 10.9.2 against a loopback registry. The package's real
`postinstall` wrote an external side-effect marker and exited 42; depengine
reported an unknown installation outcome, did not try an eligible pipx
fallback and did not record a successful installation. Ten checks passed.
This closes **one npm partial-effect scenario**, not the native image,
real multi-manager duplicate, interrupted-operation, or cross-host release
gates. New-feature freeze remains in effect.

**Correctness freeze (2026-11-22):** The product identity decision is settled
provisionally in [014](research/2026-11-22-product-direction-014.md), with
[013](research/2026-11-22-alternative-adequacy-review-013.md) correcting the
mistaken inference that overlapping competitors are adequate substitutes.
The [009–010 demonstrations](research/2026-11-22-viability-demonstration-010.md)
and [011 contract spike](research/2026-11-22-fallback-contract-spike-011.md)
identified concrete lifecycle defects. Delivery 015 addresses the serial and
native-batch **unknown-install-outcome retry** paths with a fail-closed contract;
delivery 016 blocks implicit method switching based on persisted install identity,
including native batch and `why`. Both fixes passed controlled regressions;
real-manager integration and an explicit migration/coexistence policy still
block lifting the freeze. Delivery 017 adds an opt-in tool-wide exact-version
contract with controlled tests, without changing legacy method-local version
behavior. No new recipes, methods, or unrelated feature expansion until the
remaining gates pass. See [version contract 017](research/2026-11-22-tool-version-contract-017.md).

Long-lived unfinished work. Last reviewed: 2026-11-19.

Work on the current execution model comes before adding more installer types.

## P0: correctness and security

- [x] Reject ignored adapter fields and cover every meaningful field with a
  behavior test. Static resolution, validation effects, and differential
  execution and verification probes cover every declared field.
- [x] Add typed secret references to planning and runtime resolution for the
  supported transports: Git-backed `brew-tap` and `scoop-bucket` source setup;
  request-scoped Bearer credentials for `http`, `appimage`, `android`, `msi`,
  `exe`, `msix`, `appx`, `macpkg`, and `dmg` artifact, explicit checksum, and signature downloads; GitHub release/API and
  asset authentication; origin-scoped Bearer credentials for private HTTPS
  `git` clone/fetch/same-origin recursive submodules and `cargo.git` prefetch;
  and temporary registry auth files for Docker/Podman pulls. References resolve
  at the reached operation and fail closed when missing, empty, invalid, or
  unsupported. Authenticated HTTP rejects remote plaintext HTTP (loopback is
  allowed). Env-backed secret sources are excluded from child environments;
  removal needs `--schema` for the same exclusion because state does not retain
  reference names. Unsupported authenticated operations remain rejected until
  an explicit credential transport is defined.
- [x] Restore fuzzing as a reliable CI gate. The CI manifest is checked
  against Go's runtime test listing, then every runnable target gets a bounded
  fuzz run; missing, renamed, newly added, or build-tagged-out targets fail.
- [x] Triage the security-relevant `gosec` backlog ahead of the general lint
  cleanup. The uncapped scanner now reports zero diagnostics across production
  and tests. Hardening includes archive confinement/limits, owner-only
  state/cache storage, owner-only state locks and temporary GPG key material,
  symlink rejection during snapshot enumeration, and owner-only fixture
  permissions where broader modes are not part of the test contract. Reviewed
  dynamic paths, synthetic credentials, executable fixtures, and controlled
  subprocesses use narrow call-site suppressions; see
  [`gosec-triage.md`](gosec-triage.md).
- [x] Remove the orphaned root lock artifact. No canonical root schema is
  tracked; the stale lock referenced a removed `fastfetch/http/0` method and
  lacked its method identity hash. Root-generated locks are now ignored;
  lock v1 validation remains covered by `internal/lock` fixtures and tests.

## P1: shared install semantics

- [x] Use `ResolvedInstallPlan` consistently in install, upgrade, status,
  remove, validation, explanation, and dry-run. Validation checks the static
  candidate intent; host-aware flows resolve the selected candidate once and
  reconcile observations against that plan. Native batch gates use the same
  verification as serial execution. Remove and undo verify the tracked target
  and project its resolved identity into the removal adapter.
- [x] Finish exact-version support and installed-version checks per adapter.
  All 17 methods that declare exact-version capability now have an audited
  observation path. Exact checks remain strict while observations preserve a
  different installed version as drift instead of conflating it with absence;
  the BaseAdapter matrix, Windows adapters, Cargo/Go, Conda, SDKMAN, and
  asdf/mise have regression coverage for that contract.
- [x] Make lock generation/consumption cover every supported mutable method, or
  narrow the documented reproducibility promise. Done: the promise is narrowed.
  `docs/support-boundary.md` tabulates, per selector class, what lock v1 pins and
  what it ignores, and documents every frozen failure mode plus `update` merge
  semantics; the generated `immutable-lock` capability text, the `internal/lock`
  package doc, and the ambiguous install/upgrade/update wording no longer
  overclaim; `depengine update` now preserves pins from a readable existing lock
  when it cannot re-resolve them instead of dropping them (previously it deleted
  materialized `*:auto` checksums and every pin outside `--profile`, breaking
  the next frozen install). Remaining
  selector coverage stays open in the item below and in ADR-001 open work.
- [x] Close mutable-selector locking with the universal v2 projection.
  `depengine update` now persists the immutable projection of the selected
  `ResolvedInstallPlan`; install and upgrade materialize and verify that pinned
  plan before observation or mutation. Generation is all-or-nothing: methods
  promising immutable identity but unable to resolve it return `LockUnavailable`
  and no partial v2 lock is written. Methods with a delegated contract record
  intent without promising a version pin. Persisted v2 projections are checked for exact coverage of every
  non-virtual tool in the current whole-schema install closure, including after
  profiled updates. Legacy v1 remains readable; a whole-schema update migrates
  it when every applicable tool has an immutable or delegated identity. Native
  package names can be delegated without claiming a version pin.
  Exact package pins still do not lock transitive dependency graphs. See
  [`design/adr-001-universal-lock-projection.md`](design/adr-001-universal-lock-projection.md)
  and [`support-boundary.md`](support-boundary.md).
- [x] Finish the supported typed package-source boundary. Git-backed Brew/Scoop
  sources with explicit URLs verify exact names and origins, capture a
  credential-free local HEAD revision, persist it in lock v2, and replay that
  revision during frozen source preparation. Declared revisions remain strict
  full lowercase Git object IDs; ownership remains machine-local transactional
  state rather than reproducibility data. Signing-key trust is not inferred or
  claimed: adapters without an operational trust identity leave it absent and
  cannot gain a false lock guarantee from serialized metadata.
- [x] Finish recovery for package-source and prerequisite preparation. Owner
  candidate WAL finalization now atomically saves `ToolState`, claims dependent
  prerequisite/source resources, and removes the journal. Recovered commits use
  the same idempotent transaction; ambiguous host outcomes remain fail-closed.
  See ADR-002.
- [x] Keep hooks tied to the candidate/transition that actually runs; status
  must not depend on a one-time hook having succeeded earlier. Tool-level and
  candidate-local hooks are projected into the selected `ResolvedInstallPlan`,
  scheduled only for the concrete reconciliation transition, and candidates
  with before-hooks stay out of native batching. Status drift uses a hook-free
  desired-state hash; historical hook completion is never health evidence.
- [x] Generate schema/docs metadata from adapter capabilities instead of
  scattering method-name conditionals across the codebase. JSON schema
  generation, contracttest coverage registration, environment-target
  projection (`internal/exec/environment_target.go`), validate git/container
  checks, planner identity, and app github-latest handling all derive from
  `methodkind.Contracts`. The final scattered conditional (the
  `cargo.secret_ref` execution-coverage exception, previously inlined in
  three places) now lives in one `kind.field`-keyed exclusion table in
  `internal/contracttest/execution_coverage.go` with a drift guard. Remaining
  kind-based branches implement runtime behavior that is inherently
  method-specific (for example credential transport and source/native
  execution) or native-manager knowledge; schema/docs metadata no longer
  depends on those branches.

- [ ] Implement the accepted catalog layer: project schema as intent,
  `Lookup(name)` recipes, recipe content identity, provenance, and the
  host-independent candidate sequence. See
  [`design/adr-008-catalog-layer.md`](design/adr-008-catalog-layer.md),
  [`design/adr-009-catalog-layout.md`](design/adr-009-catalog-layout.md) and
  the `dep-ixd` epic.

### Recipe lifecycle: official and independent catalogs

- [x] Provide static batch auditing of all local TOML recipes, including
  shadowed files, with deterministic JSON diagnostics and no remote execution.
- [x] Document repeatable authoring, maintenance, contribution, Git-revision
  distribution, canonical digest comparison, and explicit adoption for both
  official and independent recipe repositories.
- [ ] Evaluate practical authoring aids (for example an opt-in scaffold and
  contextual diagnostics) against real contribution friction before adding a
  new CLI abstraction.
- [ ] Introduce publisher identity/attestation only after an authenticated
  trust model is accepted; an offline audit and a Git revision do not establish
  publisher identity. Track with `dep-ygh.5` and its prerequisites.
- [ ] Establish an ongoing review process for version/checksum freshness and
  independently verified platform coverage of the official recipe library.

## P2: installer coverage

- [x] Reject installer-script payloads in download-backed methods. `http` and
  `github` download artifacts but never execute them, so `.sh`, `.ps1`, `.bat`,
  and similar installer-script targets are rejected with an actionable
  diagnostic. The supported path remains re-expressing the tool as a native
  package or the underlying managed artifact. A dedicated `script` method is
  not planned until it can declare an interpreter, a pinned script checksum,
  owned paths, and observe/remove semantics.
- [ ] Native package version pinning for v2 locks (deferred under the scope
  reduction). Native-heavy schemas already use v2 delegated entries without
  claiming immutable versions. Manager-specific pinning is not a retirement
  prerequisite and must not expand the frozen support surface.
- [x] Add typed macOS PKG/DMG and Windows EXE/MSIX/AppX installers.
- [ ] Finish lifecycle/version/source behavior for Chocolatey, Homebrew, Cargo,
  Go, Python/Node/Ruby/PHP, Conda, version managers, Snap, Flatpak, Git,
  containers, and Nix.
- [x] Add detached-signature support for offline artifacts. Done: the `local`
  method accepts `signature_path` (project-relative detached GPG signature,
  confined like `local_path`) with a required `signing_key` (key URL or
  fingerprint); the payload and detached signature stay local, while HTTP(S)
  key URLs and fingerprint lookup may use the network and `file://` keeps the
  full verification path offline. Both install paths
  verify the vendored bytes before any mutation and fail closed on a missing
  signature, missing key, unavailable `gpg`, or bad signature. Contract,
  generated JSON schema, parser probes, runtime coverage, and the schema
  reference cover the new fields.
- [x] Simplify `schema.example.toml` after scope defaults settle; add better
  candidate inspection and ambiguity errors. Done: scope defaults settled in
  ADR-004, so artifact candidates in the example declare `scope = "user"`
  instead of hardcoded `extract_to`/`link_dir` paths (fonts and
  installer/native entries keep their explicit forms); `depengine why` shows
  zero-based candidate ordinals in text and JSON, disambiguates colliding
  display names, warns only when same-kind candidates are unlabeled or reuse a
  label, and tracked-candidate ambiguity errors name every colliding
  `#ordinal "label"` candidate.

## P3: verification and v1 freeze

- [x] Expand cross-platform manifest fixtures with invalid and adversarial cases.
  The Debian/Arch/Fedora/Alpine CLI matrix replays canonical cycle,
  dangling-reference, malformed-URL, duplicate-tool, and unknown-placeholder
  fixtures plus an unsafe package-name injection fixture, asserting stable
  JSON diagnostic codes and strict-mode exit behavior. CI now schedules this
  validation-only replay on macOS, Windows, FreeBSD, OpenBSD, and NetBSD using
  target-built binaries; those platform results remain pending CI execution. The
  native lifecycle jobs on these systems still require a missing package to remain
  absent from live observation and persisted removal state after an install attempt.
- [~] Cover each method contract across validation, identity, dry-run, version,
  source, scope, environment, lock, lifecycle, idempotency, errors, and secret
  redaction. Runtime reconciliation now projects resolved identity through each
  field's `EffectVerify` contract instead of requiring execute-only identity to
  be observable. Scoped probes also report the target evidence they actually
  establish for Cargo roots, Conda environments/prefixes, and verified
  BaseAdapter scopes. Debian and official Termux dpkg-backed native observation
  now uses structured package status guarded by the dpkg sentinel; unknown or
  malformed inventory cannot authorize install or batch selection. Fedora and
  SUSE RPM-backed native observation uses strict C-locale query rows guarded by
  an installed `filesystem` sentinel; unknown state remains fail-closed across
  lifecycle operations. Fedora and openSUSE container probes cover installed,
  absent, damaged-database, status, and remove behavior. Wider RPM-version and
  provider coverage still requires conformance evidence.
- [~] Add planner fuzz/property tests and lifecycle/state invariant tests,
  including command-bearing fields, secret/redaction boundaries, source/URL
  normalization, and lock identity invariants. Plan-level properties now cover
  project-path confinement, source canonicalization, lock-document ordering and
  purity, shared-resource refcounts, serialization redaction, reconciliation
  validity, valid lock-reference normalization reaching a stable fixed point,
  and successful preparation-WAL state-machine transitions. Persisted-state
  properties now also cover deterministic round-trips of canonical ownership
  and active preparation journals plus the validation-before-mutation boundary:
  rejected states cannot replace the last known-good state file. Claim
  arbitration now has a deterministic differential property test: 300 seeded
  host views are judged both by the indexed `ClaimLedger` and by an independent
  naive reference model, and the reused index must also agree with the
  stateless entry point. Broader lifecycle/state invariants outside
  persistence remain open.
- [ ] Keep public claims aligned with behavior the implementation actually
  enforces.
- [ ] Complete [`specs/format-v1-freeze.md`](specs/format-v1-freeze.md) and run
  the v1 freeze review.

## Engineering cleanup

- [x] Retire the `update` lock v1 writer. Profiled updates require a readable v2
  projection and otherwise fail without changing the lock; native-only schemas
  use delegated v2 entries. Do not extend v1 selector coverage.
- [x] Retire the install v1 writer. Keep lazy policy execution and local
  pre-effect recovery fences; shared immutable pins require explicit `update`.
  Non-frozen installs without v2 refuse implicit replacement. No partial v2
  projection is published.
- [x] Remove unused legacy resolver/merge helpers and transient merge policy.
  Preserve legacy replay and validation tests with explicit old-lock fixtures.
- [ ] Validate the changed policy install lifecycle on real disposable hosts.
- [ ] Retire the v1 reader/application path only after designating an
  incompatible release and completing a documented deprecation window. A
  successful format-v1 freeze review alone is not sufficient. See
  `docs/compatibility.md` and `docs/support-boundary.md`.

- [x] Evolve `depengine graph` around a typed graph IR before adding a terminal
  diagram renderer. Preserve declared/effective/resolved projections and keep
  visible dependency relations separate from scheduling constraints. See
  [`research/typed-dependency-graph.md`](research/typed-dependency-graph.md).
- [x] Triage the full `golangci-lint` backlog and remove the baseline only when
  a complete run passes. Audit on 2026-09-22: 142 findings (`errcheck` 50,
  `gosec` 50, `staticcheck` 21, `errorlint` 11, `unused` 10); output is capped
  at 50 per category. Uncapped re-audit on 2026-09-23: 558 findings
  (`errcheck` 159, `gosec` 368, `staticcheck` 19, `errorlint` 11, `unused` 1);
  the per-linter cap hid the true `errcheck`/`gosec` counts. Done: an uncapped
  re-audit on 2026-09-26 found the true remaining backlog was already down to
  109 (`errcheck` 97, `staticcheck` 9, `errorlint` 2, `gosec` 1). Most of the
  558 had been resolved by prior security/lint work without the roadmap entry
  being updated. Closed the rest: unchecked `Close`/`Fprintf`/`RemoveAll`
  errors now explicit (`_ = `/`_, _ = `), the two `%v`-for-error `Errorf`
  calls now use `%w`, the deprecated `tar.TypeRegA` alias is gone, one
  capitalized error string and four `Write(Sprintf(...))` calls were
  normalized to `Fprintf`, and one test fixture's file mode was tightened to
  0600. `.golangci.yml`'s `new-from-rev: origin/master` baseline is removed;
  `golangci-lint run` now passes clean with no exemption.
- [x] Review `internal/plan/preparation.go` and
  `internal/exec/preparation.go`; split them only where the code has distinct
  responsibilities with separate invariants. Done: both files were reviewed;
  each is one cohesive state machine with cross-block coupling, so both remain
  unsplit.
- [x] Decide whether tagged `go install github.com/Khorea1/depengine@version`
  is a supported distribution path. It is not: the main module intentionally
  keeps `replace` directives for the transitive `gopkg.in` sources, while Go
  rejects version-suffixed installation when the providing module contains
  `replace` directives. The README now points users at GitHub release artifacts
  or a source-checkout build instead.
- [x] Restore a clean uncapped lint gate after the catalog and Go-release work.
  A full `golangci-lint run` on 2026-11-23 reported 10 findings (2 `errcheck`,
  5 `gosec`, 3 `staticcheck`) in `internal/httpdownload/version_go.go`,
  `internal/planner/identity.go` and two test files. Unchecked `Remove`/`Close`
  errors are now explicit, capitalized error strings and a negated conjunction
  were normalized, and four `G304` reads of test-owned temporary paths plus one
  `os.CreateTemp` sidecar read carry narrow reviewed suppressions documented in
  `gosec-triage.md`. `golangci-lint run` now passes with zero issues.
- [x] Tighten the runtime-dependency claim. Distinguish the single-file
  `CGO_ENABLED=0` release contract from platform system interfaces and Unix
  host requirements used by OS detection (`sh` and standard utilities).
  Done: README no longer claims that every platform binary has zero shared
  libraries; the release contract binds `CGO_ENABLED=0` to the depengine build,
  and CI inspects the produced Linux ELF for an interpreter or `NEEDED`
  entries. Windows uses the Go-native OS-detection fallback.
- [x] Add a concise alternatives/positioning document comparing depengine's
  project-level install model with tools such as mise, aqua, Nix, and Brewfile,
  focusing on behavioral scope rather than marketing claims. Done:
  [`docs/alternatives.md`](alternatives.md), linked from the README docs table.
- [x] Audit author variants before adding `.mailmap`; only merge identities
  confirmed to belong to the same person. Done: `.mailmap` exists and audit
  on 2026-09-23 verified it complete (7 identities, 6 aliases, no 8th
  identity on any ref).
