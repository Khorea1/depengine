# Architecture

depengine separates configuration parsing, graph ordering, and execution into
distinct packages. For user-facing setup, start with the [README](../README.md).

The Go registry and adapters define the supported methods. Adding a kind
requires rebuilding the binary and reviewing planning, authorization, lock
identity, observation and recovery together. See the [decision on external
adapters](support-boundary.md#adapter-support).

The main path is:

```text
schema.toml + manifest.toml
        |
        v
internal/config      parse, normalize, merge, validate
        |
        v
internal/graph       order tools, reject cycles, render graph views
        |
        v
internal/exec        choose candidates and run adapters
        |
        +--> internal/native
        +--> internal/ecosystem
        +--> internal/git
        +--> internal/httpdownload
        +--> other typed adapters
        |
        v
state / report / SBOM
```

`main.go` only wires the application together: signals, embedded assets,
adapter registration, and the final exit code. CLI behavior lives in
`internal/app`.

## Main packages

| Package | Responsibility |
|---|---|
| `internal/app` | Cobra commands and CLI workflows |
| `internal/config` | Parse project schemas and personal manifests, expand placeholders, merge layers, validate method kinds |
| `internal/graph` | Scheduling order, cycle detection, view projections, weak-component analysis, and graph renderers (text, mermaid, dot, terminal diagram) |
| `internal/exec` | Plan execution, adapter registry, candidate fallback, install reports |
| `internal/run` | Subprocess interface used by production code and tests |
| `internal/term` | Terminal geometry detection for width-aware output |
| `internal/platform` | Host-fact gathering (native detection plus the deprecated `DEPENGINE_DETECT_SCRIPT` override), distro-family classification, and host-version comparison |
| `internal/native` | Native package-manager definitions |
| `internal/ecosystem` | Cargo, Go, Python, Node, Flatpak, Snap, and other ecosystem adapters |
| `internal/git` | Git clone and build installs |
| `internal/httpdownload` | Download, extraction, placement, checksum/signature checks |
| `internal/source` | Package-source setup such as PPA, COPR, Brew taps, and Scoop buckets |
| `internal/scoopruntime` | Scoop-specific runtime operations shared by Windows package execution and bucket source management |
| `internal/msi` | Windows MSI install/remove lifecycle |
| `internal/lock` | `depengine.lock` persistence and validation, with bounded legacy v1 resolution |
| `internal/state` | Installed-tool state, append-only mutation journal, and cross-platform file locking |
| `internal/validate` | Structural, semantic, and environment validation |
| `internal/sbom` | CycloneDX and SPDX export |

## Adapter boundary

Install methods implement `internal/exec.AdapterV2` and are registered
explicitly during startup. Each adapter resolves an intent to a concrete
`ResolvedInstallPlan`; observation and installation then use that resolved
identity. The executor looks adapters up by method kind and does not call
package managers directly.

Tests and callers can supply per-executor adapters with `WithAdapters()`.
Production uses the process registry populated by `app.InitAdapters()`.

An `Executor` holds configuration shared across its calls, including its adapter
snapshot, per-instance overrides, and an owned copy of the configured method order.
Each `Execute` creates a fresh `runContext` with its effective clan, native manager,
and method order: a schema override applies only to that run; otherwise the
configured order applies. The context also owns the schema, report, failure and
recovery state, dependency maps, and source manager used for candidate preparation.
Host selection and source observations are not retained on the executor.

`ExplainTool` keeps its attempts-only caller contract and creates a fresh,
read-only `source.Manager` for each call. The universal lock resolver uses
`ExplainToolWithSourceRevisions(ctx, tool, clan)` to obtain method attempts and
source revisions together, without retaining source observations on the executor.

Read-only selection and candidate resolution receive the clan explicitly.
`SelectedMethods(tool, clan)` uses the configured order without modifying the
executor; resolution and verification apply native package overrides for that
call's clan. Status, upgrade, removal, and undo do not depend on a preceding run.

Subprocesses go through `internal/run.Runner`. Adapters should not call
`exec.Command` directly.

**Fallback is phase-aware.** Candidate eligibility, availability, and
read-only resolution may exclude a method and try another. After
`InstallResolved` is invoked, an untyped error, timeout or cancellation leaves
possible external effects: the executor reports a terminal uncertain outcome,
not a new manager attempt. A method may assert `exec.ErrInstallNotStarted`
only when it can prove target mutation did not start, and only when no earlier
pre-hook, prerequisite or configured source has potentially mutated the host.
A failed prerequisite with possible effects or a committed installation
also stops fallback for every owner that requires it. This applies through
transitive and shared prerequisites. A read-only availability failure can
still exclude a candidate without blocking its alternatives.

Native multi-package batch invocations have the same boundary: command failure
or an unverified member stops retries for affected tools. With state enabled,
one atomic save records every member in `install_attempts` before invoking
the manager. Failure to save blocks the batch and serial fallback. A nonzero
exit leaves every member pending, even if some packages now appear present.
After exit zero, only verified members release their markers in the same
write that records their installations. Interruption before that write can
therefore require manual inspection of the whole batch. This uses the existing
per-tool recovery procedure. A pending attempt blocks the executor before
interactive elevation and again before transaction recovery. A refusal to
retry is not automatic cleanup or a claim that a failed manager left a
package installed.
See [adapter authoring](adapter-authoring.md) and the
[015 controlled regression report](research/2026-11-22-fallback-safety-repair-015.md).

`platform.ResolveFamily()` classifies the host without inspecting installed
manager binaries. The `native` method selects one default provider for that
family. Competing managers, such as winget, Scoop, and Chocolatey, are explicit
method candidates; their order and fallback remain visible in the plan.
Binary variants may share a provider only when package identity and behavior
match, as with dnf and dnf5. The `scoop` method and `scoop-bucket` source
kind share `internal/scoopruntime`: it owns official Scoop command construction,
output decoding into semantic package/bucket records, resolved package
operations, and bucket repository location. Runtime capability checks gate each
requested version, bucket, scope, architecture, removal, or revision/location
requirement before mutation. The composition helpers allow package and source
consumers to receive the same selected runtime instance; `exec.WithScoopRuntime`
selects it for the built-in adapter and executor-owned source managers. Existing
constructors retain the official runtime as the default. Application
composition currently uses only Official; `WithScoopRuntime` is not an
application-level runtime selector.

## Configuration boundary

`internal/config` parses files and validates schema structure, but it does not
detect the current OS or import the executor. Host facts come from
`internal/platform` and are passed where needed. The executor fills missing transient
target architecture and OS metadata from those facts during candidate resolution,
so state-restored candidates can resolve host-specific artifacts without persisting
machine-specific values.

Project and personal configuration use the same grammar but different roots:
projects declare `[tools]`; manifests declare `[packages]`. Project values win
when the two layers conflict.

ADR-008 accepts a catalog layer below the personal manifest: recipes are looked
up by name and merged catalog → manifest → project, so the project schema still
wins conflicting fields and a catalog cannot enable `allow_new_tools`. The
lookup backend, CLI flags and v2 recipe content digests are implemented. The
layer contract and identity model are in
[`design/adr-008-catalog-layer.md`](design/adr-008-catalog-layer.md); the
storage layout and path resolution are in
[`design/adr-009-catalog-layout.md`](design/adr-009-catalog-layout.md).

Catalog storage is one TOML recipe per name, `<root>/<name>.toml`, with the file
system as the index. The default root is the platform config directory under
`depengine/catalog`; `--catalog` (repeatable) and `DEPENGINE_CATALOG` replace
it, and `--no-catalog` disables lookup. The first root containing a name wins;
catalog recipes participate only for project-declared names and their
transitive requirement closure, including enabled `optional_requires`. Lookup
never scans the catalog, and a missing
default root means no catalog rather than an error.

Catalog lookup rejects executable fields and credential references; shared
recipes cannot nominate the operator's env-backed tokens. A local schema or
manifest may still supply authenticated method configuration.

Each lookup retains the recipe bytes privately alongside its canonical digest.
`Recipe.Specialize` expands host facts from that snapshot rather than rereading
the path, so replacement or removal cannot mix recipe content with its digest;
a later lookup observes current content and frozen lock validation detects drift.

Optional tool requirements are declarations separate from mandatory `requires`.
The layer resolver derives selected edges from an `OptionalSelection` (none,
all, or named subset), with CLI override > personal manifest > project defaults.
Selection is applied at every catalog closure iteration and after the final
merge; the ordinary declaration merge order remains unchanged.
`Tool.GraphDependencies()` is the shared host-independent projection used by
catalog closure, validation, graph building, root selection and the full
state definition fingerprint; `EffectiveRequires(facts)` further applies
platform conditions for execution. The desired-state fingerprint retains only
mandatory edges so changing machine preferences alone does not cause owner drift. Graph-only copies can narrow this projection
without reintroducing disabled edges. Consequently the executor, prerequisite
ownership and lock coverage reuse mandatory requirement semantics instead of
introducing a separate best-effort execution path.

## Install flow

For each tool, in dependency order, the executor:

1. builds the candidate list;
2. skips candidates whose `when` condition does not match;
3. specializes a candidate carrying `distributions` into its single
   host-compatible effective form (no match: skip like `when`; several
   matches: abort the tool);
4. checks whether the adapter is available;
5. resolves lazy method dependencies and package sources only when that
   candidate is reached;
6. installs with the first candidate that succeeds;
7. records the resulting state and report data.

`method_prefer` changes candidate priority but keeps fallbacks. `method_only`
restricts the candidate list.

## Lock, status, and upgrade flows

For lock v2, `LockDocument` is the operational resolved-identity authority.
When producing a v2 document, `depengine update` obtains candidate plans
through the executor's read-only resolution path and `AdapterV2`, then persists
them only with complete supported coverage. Profiled updates require a readable
v2 lock; otherwise a whole-schema update is required. `MethodsHash` and `SourceHash` remain
requested method/source-intent metadata used for frozen validation and update
drift checks; they are not a second concrete-identity resolver. Legacy v1
method pins remain readable and are applied only through the bounded v1
compatibility path.

For a retained v2 projection entry, `update --profile` refreshes the entry
when its `MethodsHash` or source metadata is missing or differs from the
current schema. Source metadata keys are parsed from the right so tool names
containing slashes remain intact. V2 lock construction uses
`lock.NewUniversal`; compatibility `ToolPin` payloads do not override the
projection. `MethodsHash` records candidate kind/label intent, not an HTTP URL
or artifact identity.

`status` loads the v2 document into the executor and reconciles observation
against that locked resolved target directly. Its v1 path retains legacy pin
application.

`upgrade` captures the tracked `ToolState` during discovery and passes it to the
required `ExecuteResolvedUpgradeCandidate` API. That API deep-clones its config
before run initialization, recovery, or prerequisite work can mutate shared input.
Under the state lock, the executor deep-compares current tracked state with that
discovery snapshot before creating replacement WAL or removing anything. It
resolves the old schema candidate with `config.FindMethodCandidate` using its
persisted method kind and label rather than reconstructing it from the desired
candidate. The executor owns replacement: a checksummed state WAL records
intent, exact old/new candidate identities, and resource-use claims before
removal. It persists
each removal/install boundary before host mutation and installs and verifies the
resolved target. Verified tool state, release of old dependent claims, and new
replacement resource ownership are committed atomically while the replacement
WAL remains active; recovery uses
the persisted old state and target. An interrupted removal or installation
requires [explicit recovery](design/state-model.md) with
`install --resume-replacement TOOL` before any retry or adoption. The
after-upgrade hook has its own persisted boundary. The postinstall-completion
flag and WAL removal are saved together, including when the hook reports
failure. If the process stops after that
boundary but before the result is saved, recovery blocks rather than replaying a
hook with unknown side effects.

The `sbom` command reports a concrete version already recorded in state first.
If absent, it uses a matching-method immutable v2 projection entry; only a v1
lock may supply a legacy method pin. Malformed or unavailable lock data is
best-effort and does not prevent export; unknown versions remain `0.0.0`.

## Desired-state observation

Consumers share one read-only path for a resolved candidate:

```text
ResolvePlan → Observe resolved target → plan.Reconcile → VerificationResult
```

Install idempotency, `status`, `check`, `why`, upgrade preflight, and remove
consume that result. Presence alone does not establish satisfaction: known
identity fields must match the resolved plan. `absent` and `drifted` remain
distinct; `unknown` means the adapter cannot prove the desired identity, while
`broken` means observation data or verification is invalid. Upgrade and remove
fail closed for unknown/broken targets. Remove and undo also fail closed on
known drift, because removal projects the resolved (tracked) identity into the
adapter and may otherwise target a version or package that is not installed. A
proven absent target releases state and ownership without invoking the remover.

Native dpkg-backed observation (Debian, Mint, and Termux) is owned by
`internal/native`, with process execution retained in `internal/run.Runner` and
classification applied by the native adapter. It performs one structured
`dpkg-query -W` for the requested package and, unless the target itself is
`dpkg`, one structured query for the `dpkg` package sentinel. Each query is
limited to one package name; no package inventory is copied and no cached
result is reused. It relies on dpkg-query’s platform default database
directory rather than a Debian-specific path. The sentinel is a supported-host
invariant established by official Debian/Termux package sets, not a guarantee
for arbitrary forks.

Only a successful sentinel row plus an exact, parseable target result proves
state. Missing target is absent only when `dpkg-query` returns its documented
“package not found” exit status and the sentinel proves the database is healthy.
Malformed output, process/pipe errors, other exit codes, missing or unhealthy
sentinel, transitional/reinstreq states, and unqualified multiarch ambiguity are
unknown/broken; consumers must not mutate tracked state or fall back to apt
installation based on those results. Dpkg’s three-part Status field is read as
desired/error/actual: `error=ok` and `actual=installed` is present regardless of
desired `hold`, `deinstall`, or `purge`; `not-installed` and `config-files` are
absent; other actual states are unknown. A single architecture-qualified row
for an unqualified request proves presence while retaining the requested package
identity. This observation reports no version, source, or immutable lock identity.

A full installed-package inventory was rejected because it copies and parses
unrelated package records and an empty/missing database can still produce a
successful empty inventory. A combined target-plus-sentinel query was also
rejected: when the target is missing, dpkg-query may return exit 1 without
printing even the sentinel row. The independent sentinel query supplies the
needed database-health proof without parsing locale-dependent diagnostics or
adding a cache.

Native RPM-backed observation (Fedora via dnf and SUSE via zypper) runs a target
`rpm -q --qf '%{NAME}\t%{ARCH}\n'` query and, for targets other than
`filesystem`, an independent 'filesystem' sentinel query when the target
completed without transport/Wait errors and exited 0 or 1. The target itself is
the sentinel when querying 'filesystem'; transport/Wait errors and other exit
codes skip the follow-up query. Thus observation runs at most two indexed
package queries, without a full database scan or cache. `LC_ALL=C` is forced
for each query. RPM uses exit 1 for both
an absent target and query/database failures, so absence is accepted only when
the target exits 1 with exactly `package <name> is not installed\n`, stderr is
empty, and the sentinel returns exactly one `filesystem` row with exit 0 and no
stderr. Target exit 0 instead requires one well-formed matching row; exit codes
other than 0/1, different text, empty output, any stderr, malformed or ambiguous
rows, failed sentinel, and execution/pipe errors are unknown/broken. The accepted
diagnostic is locale-stable only under the forced C locale. This is deliberately
fail-closed if an RPM version changes its diagnostic or can emit it for a query
error.
Container probes on the documented Fedora and openSUSE RPM versions confirmed
that an unavailable database returns the exact absence-looking message for
both target and sentinel, while a malformed query returns exit 0 with an error
on stderr. Thus target exit status or message alone is insufficient; stdout,
stderr, exit status, and the healthy sentinel are all part of the contract.
A full `rpm -qa` scan was rejected because it
copies and parses unrelated package records and may succeed with empty output
against an unavailable database; per-run caching was rejected because installs
and removals make an inventory stale unless every mutation path invalidates it.
The conformance probes cover Fedora RPM 6.0.2 with SQLite and openSUSE Leap 15.6
RPM 4.14.3 with NDB; wider RPM/provider versions require the same evidence.
Observation reports installed package identity only: no version, arch selector,
or immutable lock identity is inferred. Other managers retain their provider-
specific protocol and need their own evidence and conformance gate.

Desired-state verification uses the normative [state model](design/state-model.md) for
reconciliation states, authority boundaries, lock coverage, preparation journals, and
ownership invariants.

## Bootstrap and adapter snapshots

`app.InitAdapters()` registers production adapters in the default registry during startup. Each
`Executor` snapshots that registry when constructed; `WithAdapters` supplies per-instance
overrides, which take precedence over the snapshot. The default registry is populated during
bootstrap; runtime-specific adapter choices belong to the executor instance. Adapter authors
should follow the [adapter authoring contract](adapter-authoring.md).

## Process-wide defaults

A few defaults are shared for one process:

| Default | Reason |
|---|---|
| default adapter registry | Composition root registers production adapters; executors snapshot it at construction |
| elevation config | One CLI invocation uses one elevation policy |
| GitHub release resolver | Reuses release lookups during one run |
| logger | One process writes one log stream |

Tests can create isolated instances where isolation matters, including a per-executor adapter override.

## Checks

```sh
go test ./...
go vet ./...
go build -o depengine .
```

The integration suite under `tests/integration` is slower and needs containers
plus network access.

### Observation is not ownership (delivery 022)

A satisfied adapter observation can prove the target is present but not who
installed it. When `install` first observes a tool with no matching state entry,
`ToolState.observed_only` is persisted as `true`; it is a read-only observation,
not authorization for removal, upgrade, replacement, source cleanup, or
prerequisite ownership claims. Repeated observations retain the marker; an
install committed by depengine creates a normal managed state record instead.
`status` and `audit` distinguish the two kinds of state. For observed-only
tools, `remove`, `undo`, `upgrade`, and automated repair fail closed; `forget`
can discard only the observation. Old on-disk state records have no provenance
bit and cannot be reclassified safely without further evidence; their previous
behavior remains for compatibility. Cross-schema physical ownership is a
separate unresolved problem.
