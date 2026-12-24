# Support boundaries

depengine can describe many ways to install a tool, but those methods do not
all provide the same reproducibility or lifecycle guarantees. This page lists
what each kind of method can and cannot promise.

## Short version

- A method accepts only the fields its adapter can carry through planning and
  execution.
- A lock pins only what its format and the method can represent. A native
  package name or a presence-only check is not a version pin. Methods that
  cannot expose a concrete identity are recorded as *delegated* entries: they
  keep complete lock coverage and replay the declared method, but they do not
  constrain the version and upgrade/status treat them as presence-only.
- Checksums cover the downloaded artifact. An archive checksum does not prove
  the bytes of each extracted file.
- depengine records what it installed, but it does not arbitrate conflicting
  installs across projects.
- Hooks, build commands, and vendor installers are arbitrary code with limited
  observation and removal semantics.

## What depengine checks

A method rejects fields it cannot honor. For example, a `version`, `scope`,
`registry`, `channel`, revision, or digest is rejected when the adapter cannot
carry it through planning and execution.

Package-manager and ecosystem adapters use their native concepts. File and
archive adapters track concrete paths, checksums, and entrypoints, so depengine
can tell what it owns and remove it safely.

### Raw files

For HTTP and GitHub raw-file installs with a literal checksum and a known
destination (`extract_to` or a scoped placement), `Observe` hashes the installed
file against the resolved artifact checksum before reporting it present. A
mismatch is `broken`; depengine will not report `already` or rewrite the global
state. If the file location is only inferred from `PATH`, a pinned raw payload
is `unknown`, not assumed satisfied.

Without a literal checksum, observation stays presence-only. A checksum written
as `<algo>:auto` is not a stable installed-file pin until concrete resolution
supplies a value.

### Archives

An archive checksum applies to the downloaded archive, not to an extracted
binary. Presence plus the archive ownership marker cannot prove the original
archive's bytes or per-project ownership. These checks do not implement a
cross-project claim ledger, prove the publisher's identity, or serialize
independent schemas that mutate the same physical resource.

For a tracked archive owned by depengine, a candidate with a concrete checksum
is refused if the recorded checksum is missing, unresolved, or different.
Presence cannot establish that the payload came from the newly pinned archive.
An unpinned candidate remains presence-only. A pinned archive with entrypoints
that is absent from managed archive ownership is also refused when present,
because an external payload cannot be matched to the archive checksum.
These guards do not verify extracted bytes.
`why` reports these refusals as `artifact_provenance_conflict` rather than
claiming the candidate is already installed. For pinned archives without
entrypoints, observation of a file at the configured destination or on PATH
is unknown rather than proof of archive identity.
Such a pinned archive is rejected before installation because its result cannot
be verified; declare entrypoints. An unresolved recovery transaction likewise
must not be finalized from file presence alone.

### Missing, broken, and unknown targets

For HTTP methods with a known file destination, `Observe` distinguishes a
missing target (`absent`) from an inaccessible or uninspectable target
(`unknown`). A dangling or unresolvable symlink at the final target is `broken`,
not `absent`. This applies even without a literal checksum. These results stop
an unsafe install fallback, but they are not physical ownership evidence.
Archive entrypoints and PATH-only methods have their own, less complete
observation boundaries.

### Ecosystem package names

The npm, pnpm, Bun, and Yarn adapters accept scoped registry package names. They
also accept npm alias specs such as `omp@npm:@oh-my-pi/pi-coding-agent`. Install
keeps the alias spec; presence, exact-version checks, and removal use the local
alias name (`omp`) reported by the package manager.

### Hooks and installer scripts

Hooks, build commands, opaque vendor installers, and similar escape hatches are
less observable. depengine cannot infer complete ownership, rollback behavior,
or desired state from an arbitrary command.

Installer scripts are outside the managed method model. `http` and `github`
download payloads but never execute them, so a `.sh`, `.ps1`, `.bat`, or similar
installer-script URL is rejected before planning. Declare a native package or
the underlying managed artifact instead. A hook can still run such a script with
explicit arbitrary-code authorization, but that path provides no observation or
removal semantics.

## Reproducibility

`depengine update` is the only lockfile writer and writes only format v2.
Its `--repin` mode rebinds intent metadata to the current declaration
without re-resolving mutable selectors, keeping pinned identities
byte-identical after a static non-contradiction proof; it refuses coverage
changes, target drift and contradicting literals, and never extends lock
v1 ([ADR-011](design/adr-011-repin.md)).
Non-frozen `install` without a lock executes current policy without shared
pins; existing v1 locks remain readable and are not extended. Mutable selectors
may resolve differently across runs. The existing local attempt journal still
fences uncertain effects. Non-frozen installs with no lock or v1 refuse
implicit replacement of drifted targets. Run `update` and `upgrade` for a
locked replacement. An existing unreadable or invalid lock fails closed.
`schema.toml` uses `depengine.lock`, while other schema filenames use
`<schema-filename>.lock` (for example `desktop.toml.lock`) to avoid accidental
writes across unrelated schemas in the same directory. All schema-aware lock
consumers accept `--lock` for an explicit alternate path. The default is based
on the **lexical filename**; symlink aliases are not automatically collapsed.
Legacy `depengine.lock` files produced from alternate schemas are not
implicitly migrated or adopted. Rename or regenerate them only after verifying
their origin; `--frozen-lockfile` fails closed when the selected lock is missing.
`update` and non-dry-run `install` take an exclusive, OS-backed transaction
lock for the **selected lockfile** before reading it and keep that lock across
resolution, execution when applicable, and final persistence for update. Competing operations
through the same path wait (and respect context cancellation), rather than
merging stale reads or overwriting one another. A persistent sidecar named
`.<lockfile-name>.depengine-txn` lives beside the lockfile; it must **not** be
removed while depengine may be running, since unlinking a held advisory lock
can split synchronization. OS locks release automatically after process exit,
including crashes. The sidecar contains no secrets and may be Git-ignored.
Directory symlink aliases are canonicalized for synchronization; a selected
lockfile that is itself a symlink is rejected for these transactions. Pure
readers still rely on atomic lockfile replacement and do not acquire this
transaction lock. This protocol does **not** arbitrate distinct lockfiles,
external processes modifying a lock without the protocol, or conflicting
physical installations across projects; those require separate global
ownership/transaction rules.
When producing a v2 lock, `depengine update` resolves selected install candidates
through the executor's read-only `AdapterV2` plan resolution, then projects
credential-free identities into an adapter-neutral `LockDocument`. A selected
method whose contract cannot expose immutable identity is projected as a
`delegated` entry instead: it records the method, package, requested intent, and
declaration identity without a concrete version. Generation requires complete
supported coverage. Profiled updates require a readable v2 lock.
New v2 documents omit legacy method-specific pins. Existing v2 locks containing
them remain readable, but a successful update discards them. In a v2 lock,
`LockDocument` is the sole operational resolved-identity authority for install, status, and upgrade;
`ToolPin` entries do not drive resolution or version selection. `MethodsHash`
and `SourceHash` validate requested method/source intent during frozen checks
and identify update drift; they do not supply concrete resolved identity.
Lock v1 continues to use its method pins through the bounded legacy
application path and remains readable.

Every successful update regenerates metadata from the **full effective schema**,
including tools from the manifest and catalog, and drops all legacy pins. It
does not treat tools omitted by `--profile` as deleted. `--prune` remains
accepted for compatibility and reports obsolete tool names from the previous
lock; it no longer changes the generated document. This does not uninstall
software, change global host state, or assign physical ownership. Combine
`--prune --dry-run` to preview without writing; JSON output includes
`pruned_tools` only when obsolete tool names were identified.

A Git revision in a v2 lock is exactly comparable when the installation
retains its checkout (`extract_to` points at the clone root, the default or
root artifact, and `managed_paths` is not active). A binary-only Go build
installed at an explicitly declared `extract_to` + `binary` path can likewise
be compared by reading the executable's embedded **clean** VCS stamp
(`vcs.revision`, `vcs.modified=false`). A stamped commit is informational, not
a cryptographic proof of publisher identity. Unstamped or dirty Go builds,
non-Go binaries, and other non-root artifacts remain presence-only. During v2
upgrade discovery, a locked Git target with a revision that cannot be observed
is reported as a terminal failure rather than presumed up to date.

### Legacy lock v1 lifecycle

Lock v1 is compatibility-only. New capabilities must not extend its selector
model. A whole-schema update migrates a readable v1 lock only when it can prove
complete v2 install-closure coverage. Methods that cannot expose immutable
identity are delegated entries rather than a reason to keep v1, so there is no
native-only fallback: a whole-schema update writes v2 with delegated entries and
an existing v2 lock is never downgraded. A plan that yields neither a pin nor a
delegation remains a hard failure. A profiled update over v1, a missing lock,
or an unreadable lock fails with exit 2 before candidate resolution, including
in dry-run mode. Run a whole-schema `depengine update` to migrate or regenerate.
Both v1 writers (`update` and `install`) have been removed. An unlocked install
is a policy operation, not a lock-generation operation. Manager-controlled
selectors (for example unversioned npm packages) may be delegated to the
manager rather than pinned before execution. No third lock format is introduced.
The v1 reader/application path and v1 frozen validation remain supported until
the compatibility policy explicitly
drops v1 lock inputs for a designated incompatible release and its documented
deprecation window has ended; freeze review completion alone is not that decision.
Until those gates are met, `ApplyLegacyV1` and v1 frozen validation are
compatibility code, not extension points. Ordinary reads and frozen validation
do not migrate. A whole-schema `depengine update` is an explicit resolution
operation; any future format-only migration must be representation-only.

Generation is all-or-nothing. A whole-schema `update` writes v2 only when every
non-virtual tool yields either an immutable resolved identity or a delegated
declaration. A method that promises immutable identity but cannot supply a
stable version, revision, digest, checksummed artifact, or required Git-backed
source revision still fails the whole update with `immutable lock identity
unavailable` and writes no partial v2 projection. Delegation is derived from the
method contract, not from the method's name: adapters whose contract cannot
represent a concrete identity (for example `native`, `aur`, `pacstall`, `snap`,
`rustup`, and `cask`) record the declared method, package, and requested intent.
Reinstall re-executes that method. Status and upgrade do not treat an implicitly
resolved version as a pin; explicit version requests remain subject to adapter
observation capabilities. Plain native package names and presence checks do not
provide an immutable version. Delegation keeps `update` usable for native-only
schemas without claiming reproducibility. Lock v1 remains readable with its
method-specific behavior; a whole-schema update migrates it when complete v2
coverage can be proven. An exact `asdf` version (including mise/Aqua) can be
represented as an immutable version identity in v2, not an artifact pin or
a registry snapshot. A versionless method that requires a concrete identity
may still fail resolution; use an explicit version or resolve it via mise
before updating.

### Catalog recipe content identity (lock v1 and v2)

A tool whose recipe comes from the catalog (including a virtual
dependency-group recipe with no methods) also pins the recipe's canonical
content digest in the lock (`recipe_digest`, keyed by tool name). The digest
is computed from the recipe TOML document before host placeholders are
expanded: the document is decoded into a map, encoded as JSON with sorted keys,
and hashed with SHA-256. Comments, whitespace and key order do not affect it,
and the same recipe yields the same digest on every host. Every field is
covered, including fields that never reach the resolved plan (`extract_to`,
`link_dir`, `entrypoints`), so a changed URL, checksum or layout is detected even
when the method sequence and source identity are unchanged.

Install validation fails closed when an existing lock has no digest for a
catalog-sourced tool, the stored digest differs from the current recipe, or a
selected tool previously pinned as catalog-sourced no longer resolves from a
catalog. A catalog revision is only a retrieval hint, not verification.
A non-frozen install without a lock does not persist recipe digests in a
project lock. V1 retains its existing selector classes and frozen requirements;
an existing partial lock is not necessarily frozen-ready. A
whole-schema `depengine update` can explicitly accept new content and produce
a v2 projection when coverage permits. On an existing v2 lock, a `--profile`
update requires a whole-schema refresh when a retained recipe digest changes. Older
clients reject `recipe_digest` in v1; outside frozen mode they may continue
without the lock, so do not use them with an extended v1 lock.

`depengine import` previews that same canonical digest and writes the recipe
as authored, so the identity shown before writing is the identity the lock
pins. Import also enforces the integrity floor for downloaded artifacts; the
lock's frozen validation still fails closed on a changed recipe.

An exact package version constrains one package. A fully locked package graph
also needs immutable identities for its dependencies.

Current ecosystem adapters should therefore be treated as best-effort for
reproducibility. Their behavior is covered by unit tests, often through fake
runners, while real registry and package-manager integration coverage varies by
platform.

The useful identity terms are:

| Term | Meaning |
|---|---|
| requested identity | What the schema asks for, such as `1.2.3`, `stable`, a branch, or `latest` |
| resolved identity | The concrete version, release, commit, or artifact selected during resolution |
| locked identity | Immutable information persisted in `depengine.lock` for methods the lock model supports |

Digests and commits are stronger replay inputs than mutable tags, branches,
channels, or URLs.

Existing legacy lock v1 files cover each selector class as follows (historical
format semantics, not a current writer contract):

| Selector requested in schema.toml | Pinned in depengine.lock? | Note |
|---|---|---|
| `{latest}` inside a literal `url` | Yes | The resolved release tag is stored as a pin and substituted into the URL before adapters see it. |
| Latest release of a repo-backed method: `repo` present, `release` empty or `"latest"`, and no `branch` (the `repo` + `asset` forms of `github`, `http`, `appimage`, `android`, `msi`, `exe`, `msix`, `appx`, `macpkg`, and `dmg` qualify) | Yes | The latest release tag at resolution time is stored as a pin; installation resolves the asset only within that pinned release. |
| Literal `checksum = "<algo>:<hex>"` | Yes | Recorded alongside the method. The schema's literal value still governs, because the lock only substitutes a checksum into `*:auto` and checksum-less local declarations. |
| `checksum = "<algo>:auto"` | Yes, once materialized | An existing v1 file may carry a previously materialized digest. Frozen validation requires that pin and never computes one. Install no longer materializes pins into a project lock. |
| `local_path` artifact | Yes | The content digest is computed during lock resolution even when the schema omits a checksum. |
| Exact ecosystem version (`version = "1.2.3"` on npm, pip, cargo, go, ...) | No | `version` is never written to the lock, and the dependency graph behind it is not locked either. |
| HTTP Go release metadata (`version_source = "go-json"`) | Yes in lock v2 | Resolves latest, a moving major.minor patch line, or an exact published Go version to a concrete download URL and SHA-256 from the declared JSON metadata. Immutable lock projection stores the selected artifact hash and version; frozen installs do not re-query Go metadata. Lock v1 remains compatibility-only. |
| Plain npm, pnpm, or Yarn Classic registry package without `version` | Yes, package version only | The selected manager resolves the registry's `latest` dist-tag to a concrete version. The lock also hashes the requested package and declared registry; frozen installs reject drift and install `pkg@version` without re-querying `latest`. Dependencies and an undeclared registry selected by local manager configuration are not pinned. An explicit `version = "latest"`, package alias, URL, path, or already-versioned package spec is outside this coverage. |
| Native package install (apt, dnf, pacman, brew, ...) | No | Native methods carry no version field for the lock to record; lock v2 records a delegated entry instead of a pin. |
| Git `branch` or `tag` | Yes | Lock v1 stores the requested selector plus its concrete 40/64-hex commit. Annotated tags use the peeled commit; install reuses the locked commit without `ls-remote`, and frozen mode rejects a missing pin or selector drift. |
| `cargo` git source (`branch` or `tag`) | Yes | The requested branch/tag remains in schema intent, while lock v1 stores the concrete commit resolved through Git. Install uses `cargo install --git ... --rev <commit>`; frozen mode rejects a missing pin or selector drift. |
| `cargo` git source (`rev`) | No extra pin | `rev` is already an explicit immutable selector in schema; lock v1 adds no second copy. |
| Container `tag` (including implicit `latest`) | Yes | Lock v1 stores the requested tag plus the immutable OCI manifest digest resolved through the registry API. Install, status probes, and removal reuse the digest; frozen mode rejects a missing pin or tag drift. |
| Snap channel or track | No | The lock records no resolved snap revision. |
| Flatpak `branch` | No | The lock records no resolved commit on that branch. |
| `rustup` toolchain selector | No | A channel (`stable`, `beta`, `nightly`) is mutable and the lock records no resolved toolchain release. An exact release selector (`1.83.0`) is already immutable in schema. Toolchain components and targets are not modeled or observed, so they are outside lock coverage too. |
| `sdkman` or `asdf` version (including mise's `aqua` backend) | No | The lock records no resolved version, Aqua registry snapshot, artifact digest or verification policy. An exact version in the recipe fixes only the requested version string; mise selects and verifies the artifact according to its configured registry. |
| Selectorless kinds (`cask`, `mas`, `aur`, `apm`, `vscode`, ...) | No | There is no selector for the lock to pin. |
| Artifact method with no `checksum` | No | Downloaded content is unpinned. |
| Explicit literal selector (`release`, `branch`, `version`, `rev`, or `digest`) | No; fixed by the schema | The same literal value is requested on every run, so the lock adds no constraint of its own. It also records nothing about where a mutable request such as a git `branch` or an exact package `version` resolved. |
| Candidate host package sources (`sources = [...]`) | Declaration identity plus Git-backed source revision preflight | Lock v1 hashes source `kind`/`name`/credential-free `url` and an optional Brew/Scoop `revision`; frozen validation rejects declaration drift. A declared revision is compared with the local source HEAD at preflight. For a locked Brew tap revision, Homebrew auto-update is disabled on that package-install child process. This does not pin tap formula content, dependencies, or artifacts, and does not prevent a concurrent external `brew update`; PPA/COPR publication state and signing-key trust remain unpinned. |

For Debian, Mint, and Termux native installs, package observation proves only
installed presence from the host dpkg status database. For Fedora and SUSE
native installs (dnf, dnf5, yum, zypper), observation makes up to two indexed
RPM queries per package: one target query, plus the `filesystem` sentinel when
applicable. A `filesystem` target reuses the target query; transport/Wait errors
and target exit codes outside 0/1 skip the follow-up. `LC_ALL=C` is forced; it
reports absence only for RPM's
exact `package <name> is not installed` diagnostic with empty stderr and a
separately verified installed `filesystem` sentinel. This bounded protocol uses
no full inventory or cache. Container probes cover Fedora RPM 6.0.2/SQLite and
openSUSE Leap 15.6 RPM 4.14.3/NDB. Empty output, query diagnostics, malformed or
unavailable databases, and process errors remain unknown/broken; other RPM
versions and providers require conformance evidence before support is widened.
Neither protocol resolves package version. Native entries in lock v2 remain
delegated: they record the declared package and method, not a version pin. If
dpkg or RPM state cannot be proven, destructive lifecycle operations fail
closed rather than treating the package as absent. Other package managers retain
their own observation contracts until independently evidenced.

For the legacy lock v1 subset, `depengine install --frozen-lockfile` fails
closed when:

- the lockfile is missing, unreadable, or written for an unsupported version;
- a tool's method identity is absent from the lock, for example because the
  tool was added after the lock was written;
- the stored method kind and label order no longer match the schema;
- a required supported pin is missing.

Required pins currently include repo-backed latest GitHub releases, `{latest}`
URL templates, implicit local-artifact digests, resolved `*:auto` checksums,
concrete commits for direct-Git or Cargo-Git branch/tag selectors, immutable
digests for mutable container tags, and concrete versions for plain unversioned
npm, pnpm, and Yarn Classic packages. Candidate host sources also require their
stored source-identity hash to be present and match the schema.

Frozen mode does not perform checksum TOFU to create a missing auto-checksum
pin. A normal non-frozen install may verify or materialize the checksum during
artifact handling, but no longer persists a project-lock pin. `depengine update`
does not download the remote payload solely to compute that digest.

Frozen validation follows the effective install closure after
`--only`/`--skip`/`--profile` filtering. Dependencies pulled into that
closure are still validated, while deliberately omitted tools do not make a
partial/profile install fail frozen validation.

`depengine update` accepts a changed method or package-source identity. It
re-resolves the lockable selectors for every tool in scope, either the whole
schema or only tools matching `--profile`, and refreshes those pins and their
stored identity hashes. Pins the fresh resolution cannot recompute, such as an
already-materialized `*:auto` checksum, are carried over from the existing
lock if the artifact declaration still matches. A `--profile` update requires a
readable v2 lock. It preserves an omitted pin only if its retention proof
matches both the prior projection and the current effective intent, recipe,
candidate policy and target. A changed or missing proof requires a whole-schema
update. Existing v2 locks without this metadata still work for install.
A whole-schema update writes the proofs. The final projection must cover every
applicable non-virtual tool in the whole-schema install closure exactly. If the schema added an
out-of-profile tool that the previous
projection cannot supply, the profiled update fails without rewriting the lock;
a whole-schema update is required. If the existing lock is unreadable or has an unsupported version, a whole-schema
`update` warns and regenerates from fresh resolution; a profiled update refuses
without rewriting it. A plain `depengine install` never changes stored method or package-source identity:
frozen installs fail validation against a changed identity. Non-frozen legacy
installs reject changed pinned npm, pnpm and Yarn package selectors and keep
stored method/source metadata. They resolve missing supported pins only for reached candidates and
persist those identities before candidate effects. Unreached alternatives are
not resolved; a partial v1 lock may not be frozen-ready.

This check is intentionally narrower than universal immutable resolution.
Package-manager constraints, channels, and other selectors not represented by
legacy lock v1 are not made immutable by `--frozen-lockfile`. Direct Git and
Cargo Git branch/tag selectors persist concrete commits, container tags
persist concrete OCI manifest digests, and plain unversioned npm, pnpm, and
Yarn Classic packages persist a concrete package version. These pins do not fix their dependency graphs. The method identity hash also covers method kind,
label, ordering, and whether a candidate was inferred by shorthand rather
than declared explicitly — materializing a shorthand fallback as an explicit
candidate changes the identity, and locks written before that distinction
entered the hash match neither form and fail frozen validation until
`depengine update` rewrites them or `update --repin` rebinds the hash
without moving pins — rather than every requested field inside a candidate;
candidate host-source declarations are covered separately by source hashes.
After changing resolver details that keep the same kind/label, run
`depengine update`; the universal lock projection
([ADR-001](design/adr-001-universal-lock-projection.md)) closes this
requested-identity gap: `update` resolves the selected install candidate,
projects its resolved identity into a v2 `LockDocument` (pinned when the method
exposes concrete identity, delegated otherwise), and persists it
without legacy pins. Install and upgrade check the selected method and
requested intent; immutable entries also enforce their resolved identity.
Delegated entries do not pin a version, including under `--frozen-lockfile`.

Older depengine versions do not recognize the `delegated` stability value in a
v2 projection. Frozen operations reject such a lock; non-frozen older commands
may treat it as unreadable and continue without it or regenerate it. Do not use
an older binary with a lock containing delegated entries.

## Scope and environments

`scope` describes who owns an install, usually user versus system/global.
`environment`, `prefix`, and install roots select a target namespace. Profiles
select which declared tools an operation targets; they do not select a
namespace. These are separate settings.

An adapter should use the same target for install, check, version reporting,
and remove. If the underlying tool cannot identify that target reliably,
depengine should not expose a field that implies it can.

Desired-state checks reconcile the resolved plan with the adapter's reported
identity. `unknown` means depengine lacks authoritative observations for one or
more desired fields; it does not mean the target is absent. `broken` means the
observation is invalid or verification failed. Destructive upgrade and remove
operations stop for either state. Remove and undo also stop on known `drifted`
identity, because the projected removal target would no longer match the host.

## Package sources

HTTP/GitHub `.deb` artifacts are unsupported: depengine rejects them before download or dpkg mutation because it does not persist the exact package identity needed to observe or remove the installed package. Use a native package-manager method for Debian packages.

A package source, registry, remote, bucket, or channel selects where a package
comes from. Adding a host-wide repository, PPA, COPR, Brew tap, or Scoop bucket
is a separate machine mutation.

Source setup happens only when the relevant candidate is reached. Cleanup needs
ownership evidence so depengine does not remove a source shared with other
tools or created outside depengine.

For Git-backed Brew taps and Scoop buckets with an explicit URL, presence is
not established by name alone: depengine verifies the configured repository
origin. A same-name source with a different origin blocks that candidate rather
than being adopted as external/shared state. Source preparation persists the
credential-free URL alongside the transactional journal so recovery uses the
same verification rule.

For containers, `source` is the repository name, including an optional registry
host. Tags and digests are separate fields.

## Offline artifact bundles

`depengine bundle export --lock <path> --output <directory>` exports eligible
artifact payloads referenced by a readable v2 lock. The default lock path is
`depengine.lock`; the output path is required and must not already exist.
Export currently supports locked HTTP/GitHub artifacts with a URL and a
literal `sha256:<hex>` checksum. Export downloads each payload with a default
4 GiB per-artifact limit (overridable via `DEPENGINE_DOWNLOAD_MAX_BYTES`) and
verifies its bytes against the lock before writing the payload and manifest.
A download must send response headers within 30 seconds and receive data at
least once every 60 seconds. Both are inactivity bounds, not total transfer
deadlines, so large payloads remain supported while they keep progressing;
override them with `DEPENGINE_DOWNLOAD_HEADER_TIMEOUT` and
`DEPENGINE_DOWNLOAD_IDLE_TIMEOUT` (Go duration syntax, positive values).
If an artifact has no fixed SHA-256 checksum, export fails instead of guessing
or computing a trust-on-first-use pin. Signature-backed artifacts are
unsupported and cause export to fail; the bundle does not carry signature
sidecars or signing keys, and does not perform signature verification.

To consume an exported directory, run
`depengine install --frozen-lockfile --bundle <directory>`. Bundle installation
requires a readable current v2 lock. It validates the bundle against the locked
artifact identities and checksums used by the install; invalid, missing, or
mismatched payload entries fail before execution. The lock and project schema
remain required.

This feature is an artifact-payload cache for that supported subset, not a
complete offline installation mode. It does not bundle dependency graphs,
package-manager metadata or repositories, resolution results beyond the
locked artifact identities, or other network-dependent inputs. Language and
system package managers may still contact registries or repositories and may
resolve or fetch transitive dependencies independently. Frozen-lockfile
validation rejects detectable drift and missing supported pins, but cannot
make unrepresented external state immutable. Do not treat a bundle as a
guarantee that installation or resolution will succeed without network access,
nor as a substitute for signature verification or upstream trust.

## What depengine cannot promise

depengine cannot make an external package manager transactional, give it
immutable resolution if the manager does not provide it, normalize every
version syntax, or prove that an upstream package is trustworthy.

New method options should be represented by validated fields with defined
runtime behavior. Generic argument bags are avoided because they hide details
depengine needs for checks, removal, locks, and dry runs.

## Global state across schemas and undo

Lockfiles are independent per schema, but the v5 installation state is global
per user. It currently records tools by logical name, not per-project claims.
Separate `schema.toml` and `desktop.toml` lockfiles therefore do **not**
prove that their requested global installations can coexist. Two names may
address one physical executable, while one name may be requested by multiple
projects with incompatible versions. The last-written `schema_path` in the
state file is diagnostic metadata, **not** proof of ownership of each tool.

`undo` removes only additions relative to a snapshot; it cannot restore
previous tool versions. Before any removal it rejects a snapshot whose
recorded schema differs from the current state's recorded schema, a legacy
snapshot containing tools without schema provenance, or shared tool entries
whose recorded identity changed since the snapshot. Additions are then split by
the per-tool `owner_schema_path`: records owned by another schema are preserved
and reported, and a first-install snapshot without schema identity falls back
to the current last writer. On success it removes only the newly added entries
whose physical removal completed, releases their shared-resource claims
(retaining any zero-ref records, since undo does not verify host cleanup), and
does not resurrect entries independently removed since the snapshot.

This is a **partial safety barrier**, not project isolation: a single
`schema_path` cannot reveal every intervening schema, unknown or inherited
ownership, and a snapshot from an empty global state cannot prove exclusivity.
Do not use `undo` or `remove --all` as a project-scoped cleanup mechanism on
shared hosts. Proper isolation requires a host-local claim ledger keyed by
schema identity and verified physical resources, plus transaction-level
serialization across writers. Until that exists, prefer scoped removal with
explicit verification and review of the observed target.

## Adapter support

On 2026-12-19 the maintainer [closed the external kind proposal as a
product goal](https://github.com/Khorea1/depengine/pull/189#issuecomment-7876932913).
A new kind requires a new build. TOML remains supported. The decision leaves
the revision 2 design and lock format unchanged.

The external npm adapter in [the experiment](https://github.com/Khorea1/depengine/tree/66c16fba0d02bbd869173573daa0b1a64cf00de9)
is a regression sentinel for an existing kind. It compares normal operation,
interruption and replacement against Go npm. The released path uses Go.
The experiment grants no permission to load third-party Lua. That would
require an isolated worker and a trusted root.

The design required zero new ecosystem-specific Go knowledge. Even the
single npm example needs a dedicated 153-line Go adapter in
`internal/ecosystem/lua_npm.go`, including inventory checks and authorization
of install and remove operations. Two isolated opam switches can report
different versions of the same package. A package name alone cannot tell
the engine which installation to observe or remove.

Repeating the bridge would require maintaining per-kind policy and recovery
tests with each build. Moving those decisions to scripts would require a
separate trust boundary and a way to verify target identity and mutation
authority. Keeping the experiment separate leaves its maintainers responsible
for rerunning npm parity when the Go contract changes. It adds no runtime
dependency to the supported binary.
