# File format compatibility

depengine stores three independently versioned formats:

| File | Version field |
|---|---|
| project schema / personal manifest | `schema_version` |
| lockfile | `version` |
| installed state | `version` |

The universal projection embedded in `depengine.lock` carries its own separate
version field, `lock_version`.

These are file-format versions. They are not depengine release numbers, and a
change to one format does not require the others to change.

## Current status

All formats are still pre-freeze. Readers accept only these versions:

| Format | Accepted versions |
|---|---|
| project schema and personal manifest | `schema_version = 1` |
| catalog recipe | `recipe_version = 1` |
| lockfile | `version = 1` and `2` |
| installed state | `version = 4` |

A whole-schema `depengine update` writes lock v2 when every non-virtual tool in
the install closure has either an immutable resolved identity or a delegated
entry. Delegated entries do not pin versions. If a selected tool has neither,
the update fails closed and leaves an existing lock unchanged. An existing v2
lock is never downgraded. A profiled update requires a readable v2 lock and
otherwise fails with exit 2; a whole-schema update is the migration step.
Successful full and profiled updates omit redundant v1 pins from v2 files.
Existing v2 files containing those pins remain readable. `--prune` now
reports obsolete metadata removed by normal regeneration.

ADR-008 (accepted 2026-10-25) adds a catalog layer that supplies recipes by
name. The lookup backend, CLI flags, and lock v2 recipe digests are implemented.
A catalog-sourced tool pins a canonical digest of its recipe. Frozen validation
fails closed when that digest is missing or changed. V1 also accepts and checks
recipe digests in existing v1 locks; a whole-schema update writes
the v2 projection. Older clients do not accept the extended v1 envelope.

ADR-009 fixes the storage layout: one TOML recipe per name under the platform
config directory, with `--catalog`/`DEPENGINE_CATALOG` overrides and
`--no-catalog`. With no catalog root present, existing schemas behave as before.

Condition semantics are part of the schema contract before the v1 freeze
([environment conditions spec](specs/environment-conditions.md)). `kernel_min`
and `kernel_max` are additive; `kernel` remains exact. The three-state
`is_wsl`/`is_container` behavior is intentionally fail-closed: on a Linux host
where detection is inconclusive, `is_wsl = false` and `is_container = false` do
not match. `{is_wsl}` and `{is_container}` expand to `unknown` in that case.

None of these numbers is yet a promise that every future depengine release will
read every file written today.

Until the [v1 freeze gate](specs/format-v1-freeze.md) is complete:

- readers accept only the versions listed above and reject every other version;
- unknown older or newer versions are rejected;
- there are no implicit legacy parsers;
- normal reads do not silently migrate files;
- a breaking format change may still happen, but code, tests, examples, and
  documentation must change together.

## After a format is frozen

Once a format is frozen, its version becomes a compatibility contract. A
breaking grammar or meaning change requires a new version.

Readers must inspect the version before interpreting version-specific fields.
Syntactically valid TOML or JSON is not enough to treat an unknown version as
the current format.

### Schema and manifest

After schema v1 freezes, `schema_version = 1` means the frozen v1 grammar and
semantics. A breaking change requires `schema_version = 2` or later.

If depengine supports multiple frozen versions, parser dispatch must be
explicit. Any migration should produce a new file instead of silently rewriting
user-authored configuration during a normal read.

### Lockfile

Lock compatibility is independent of schema compatibility. A lock records
resolved identities, so an unknown lock version must be rejected before entries
are consumed.

Reading a lock never rewrites it. `depengine update` is the only operation
that promotes a version `1` lock to version `2`; a whole-schema run must cover
every tool with either an immutable pin or a delegated entry. Delegated entries
do not pin versions. Install does not rewrite either lock version.
Older v2 readers reject delegated entries; frozen operations fail closed, while
older non-frozen commands may ignore or regenerate the unreadable lock.

A future lock migration must convert representation without re-resolving
mutable dependencies. Re-resolution is an update, not a format migration.

#### Legacy v1 retirement gate

A format-v1 freeze review does not by itself retire lock v1. `ApplyLegacyV1`
and v1 frozen validation remain supported until the project
explicitly adopts a compatibility policy that drops v1 lock inputs for a
designated incompatible release and documents a deprecation window; removal is
permitted only after that window ends. Until then, lock v1 retains its existing
method-specific read, application, and frozen-validation behavior.

Current decision: defer scheduling an incompatible release and a deprecation
window for lock-v1 retirement. Retain existing v1 read, application, and
frozen-validation behavior; do not extend v1 selector coverage. Revisit
retirement only when measured maintenance burden or migration readiness makes
the break worthwhile. This keeps the convergence direction unchanged: v2
remains optional with frozen scope, and v1 retirement still requires an
incompatible release to be designated, a deprecation window to be announced,
and that window to end before removal. No v1 removal is authorized by this
document.

Migration readiness must account for the fact that a whole-schema
`depengine update` from v1 to v2 re-resolves dependencies and candidates. It is
not a lossless, format-only migration and may change resolved outcomes; assess
that risk before scheduling retirement.

The profiled-update v1 writer is retired: every successful `update` writes a
complete v2 projection. The install v1 writer is also retired. Without a
lock, non-frozen install resolves reached candidates without persisting shared
pins; existing v1 locks apply their available pins without adding new ones.
Existing unreadable locks fail closed. Non-frozen installs with no lock or v1
do not implicitly replace drifted targets. Do not extend v1 selector coverage. Ordinary reads, frozen validation, install, and status do not migrate a
lock. Any future format-only migration must be representation-only; the current
whole-schema `depengine update` is an explicit resolution operation, not a silent
format migration. See [the lock v1 lifecycle](support-boundary.md#legacy-lock-v1-lifecycle).

### State

State compatibility is also independent. Unknown state must not be treated as
empty state because lifecycle operations depend on recorded ownership.

Automatic state migration is only safe when it is deterministic,
transactional, and preserves the original data on failure. Otherwise migration
should be explicit.

## Command deprecations

`depengine upgrade` and `depengine undo` (including `rollback`) are deprecated
as of the release that first announces this change. Both remain functional with
their existing safety checks for at least six months after that release; no
removal date is set. The window starts with the announcing release, not with
this document. `undo` applies the same provenance gate as `remove`: records
without `OwnerSchemaPath` are preserved and make the command exit non-zero.
Use `status` and `why` to inspect state, then the responsible package manager
for updates or rollbacks. Removing either command requires a separately
announced incompatible release after the window ends.

`depengine sbom` and `depengine bundle export` follow the same window policy.
They remain functional with their existing output contracts for at least six
months after the announcing release; no removal date is set. Prefer the
responsible manager's inventory or an external SBOM tool, and
`install --frozen-lockfile` with a readable v2 lock; for offline use, mirror or
vendor artifacts through the responsible manager. Human deprecation warnings go
to stderr, and `bundle export --format=json` keeps machine output clean. Both
exports are snapshots, not reconciliations against the current target, and say
so in their output metadata: the SBOM carries the declaration (CycloneDX
`metadata.properties` entry `depengine:snapshot`; SPDX document `comment`),
and bundle format version 2 records it in the manifest `snapshot` field
(version 1 bundles remain readable).

## CLI flag deprecations

`depengine install --verbose` is a deprecated no-op: detailed per-tool output is
already the default, and `--quiet` selects the quieter mode. The flag keeps
working with a warning through the 1.x line. Removal is scheduled no earlier
than 2027-06-30; until then, scripts may keep passing it, and new code should
use `--quiet` instead.

## Machine-output envelope

Every command that emits records writes one JSON document to stdout with the
shape `{"version": 1, "command": "<path>", "data": <payload>}` (see the
[machine-output section](cli-reference.md#machine-output)). `version` is the
envelope version and is independent of the schema, lock, and state versions
above.

Adding fields inside `data` is a compatible change. Removing or renaming a
field, changing a `command` value, or moving a payload out of `data` is an
incompatible change and requires a new envelope version.

## CLI language selection

Command summaries are English by default. Localization is opt-in and gated on
`DEPENGINE_LANG` (`en` or `pt`; a locale spelling such as `pt_BR.UTF-8` is
accepted). POSIX locale variables (`LANGUAGE`, `LC_ALL`, `LC_MESSAGES`, `LANG`)
are deliberately ignored so a partially translated CLI never appears just
because the host locale is Portuguese.

Coverage is limited to command `Short`/`Long`/`Example` text. Flag descriptions,
errors, warnings and logs remain English until a complete message catalog
exists. This is the documented coverage contract: opt in explicitly instead of
mixing languages implicitly.

## Legacy host-detector override retirement gate

`DEPENGINE_DETECT_SCRIPT` remains supported by `internal/platform` as a compatibility shell around native Go detection. Do not remove the variable or its behavior until all of these conditions hold:

- a maintainer explicitly decides to include the incompatible removal in a release;
- that release's deprecation window is documented before removal; and
- automated tests prove default native detection and dry-run zero-execution behavior with `DEPENGINE_DETECT_SCRIPT` unset.

Until then, keep the explicit override and native default unchanged. This gate does not schedule a release or authorize removal by itself.

## Freeze gate

Public docs should not describe v1 as a stable backward-compatibility guarantee
until the criteria in [`specs/format-v1-freeze.md`](specs/format-v1-freeze.md)
are complete and the freeze review is accepted.
