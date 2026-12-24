# Changelog

## Unreleased
- Method identity now distinguishes a shorthand-inferred candidate from the
  same candidate declared explicitly. Locks written before the distinction
  entered `methods_hash` fail frozen validation as methods-changed;
  `depengine update --repin` rebinds the hash (and the projection
  declaration-form bit) without moving any pin, or a full `update` rewrites
  the lock.
- Add `depengine update --repin`: assisted acceptance of declaration drift
  (recipe edits, fallback candidates, method relabels) that rebinds intent
  metadata to the current declaration while keeping every pinned identity
  byte-identical. It resolves nothing, probes no adapter and touches no
  network; drift it cannot prove compatible refuses and leaves the lock
  untouched. Requires a v2 lock; lock v1 is never repinned. See
  [ADR-011](docs/design/adr-011-repin.md).

## v0.3.0 — 2026-12-01
- `upgrade --json` now uses the standard machine-output envelope even when
  no tools need an upgrade. Read counters and `results` under `data`. Scripts
  that also support the older flat no-op response can use
  `jq '.data.upgraded // .upgraded'` to read the upgrade count.
- Restrict the policy-validation scratch cleanup to directories the script
  created, and remove the cross-platform runner's scratch build directory on
  exit, so an operator-provided `DEPENGINE_POLICY_WORK` is never deleted.
- Correct the lock contracts in local agent notes and harness comments: lock
  v1 is read-only for install, a successful `update` writes a complete v2
  projection, and a non-dry-run install acquires only the transaction guard.
- Reclassify platform evidence by the lifecycle actually exercised: the Mint
  namespace artifact pilot and the Termux rootfs are Level B, while
  detection-only Android and the no-manager smoke are Level C.
- `update` now says a native candidate is missing from the *current* package
index and that `update` never syncs it, instead of claiming the package does not
exist in the repository. On a system with an empty or stale index the old error
was misleading: `install` syncs the index and installs the same package, while
`update` requires the manager's index to be synced first. Exit status and
resolution behavior are unchanged.
- Report an unavailable native candidate during `install --dry-run` as missing
from the *current* package index, naming that the index would be synced before
install, instead of claiming the package does not exist in the repository. A
dry run cannot sync the index without mutating the host, so the previous reason
was false on a stale or empty cache: a real install synced first and installed
the same package. Candidate selection, exit status and reason codes are
unchanged.
- Add [`docs/platform-matrix.md`](docs/platform-matrix.md): priority versus
evidence for Arch, Debian/Mint, Termux and Windows, secondary and community
targets, maintenance measurements, and remaining gaps. Windows CI evidence is
Chocolatey only; the matrix does not claim winget, Scoop or MSI lifecycles.
- Run the planning-policy fixture (selective roots, transitive `requires`,
preference and fallback) in the Arch and Debian cross-platform suites and on
the Termux rootfs after `pkg update`. Policy commands remain read-only, and
the schema is copied to scratch so no root-owned lock artifact is left in the
bind-mounted tree.
- **This release starts the lifecycle deprecation window.** `upgrade` and
  `undo` (including `rollback`) remain available with their existing safety
  checks for at least six months after this release; no removal date is set.
  Inspect `status` and `why`, then use the responsible package manager for
  updates and rollbacks. `undo` now refuses records without `OwnerSchemaPath`,
  matching `remove`, and preserves them.
- Deprecate `sbom` and `bundle export` with the same compatibility-window
  policy: both remain functional for at least six months after this release;
  no removal date is set. Use the responsible manager's inventory or an
  external SBOM tool, and `install --frozen-lockfile` with a readable v2 lock.
- Fail closed before a mutating install when the cross-state registry or a
  registered state root cannot be read; `why` reports the same refusal.
  Registry publication no longer overwrites corrupt evidence.
- Remove the unused non-persisted claim-ledger prototype and document ADR-010
  as a historical record; persisted resource ownership and recovery state are
  unchanged.
- Prefer mise/Aqua delegation for the `kubectl` recipe on Linux x86_64 after
  the validated 1.37.2 pilot, retaining native and pinned HTTP fallbacks on
  platforms without that evidence.
- Reject explicit mise backend candidates during resolution when mise is absent,
  even if asdf is installed, preserving safe fallback to other methods.
- Accept canonical Aqua subtool IDs (`aqua:owner/repo/tool`) in `catalog new`.
- Remove the unused v1 lock resolver and merge implementation. Existing v1
  locks remain readable and applicable; the declarative selection policy is
  unchanged.
- `install` no longer creates or modifies project lockfiles. Run `update` to
  generate a complete v2 lock; existing v1 pins remain readable. Unlocked
  non-frozen installs delegate mutable selectors when supported and do not
  promise cross-run pins. Non-frozen installs without v2 refuse implicit
  drifted-target replacement. Invalid existing locks fail closed; local
  mutation and recovery barriers remain unchanged.
- Successful v2 lock updates no longer copy legacy v1 pins. Existing locks
  with those pins remain readable; the v2 projection is authoritative.
  `update --prune` reports removed tool metadata, which is now dropped on
  every update. `update --format json`
  now emits the machine output, including `pruned_tools` when requested.
- `update --profile` now requires a readable v2 lock (exit 2 otherwise,
  including dry-run). Run `depengine update` without `--profile` to migrate or
  regenerate first. Failed profiled updates leave the lock unchanged. All
  successful updates now write complete v2 projections. Update reports no longer interpret
  delegated versions as pins.
- Remove the `steamcmd` method. Schema validation accepted it while every
  ordinary install failed closed before mutation because an installed server
  identity cannot be observed, so the declaration could never be satisfied. A
  schema that still declares it now fails validation as an unknown method
  kind; use a container image or the host's native manager for dedicated
  servers.
- Cross-root coordination now compares declared methods that write the same
  package database. A record created by `aur` (pacman), `deb` (dpkg) or an
  explicit manager kind (`pacman`, `apt`, `winget`, ...) is visible to the
  matching `native` operation for the same package, and the reverse, so a
  removal or replacement can no longer slip through because the method labels
  differed. A kind whose database cannot be named keeps its own namespace, and
  a different database remains unknown overlap rather than proof of isolation.
- Serialize methods that mutate the same package database in one process. The
  `aur` method now shares the pacman slot with `native` as its comment already
  claimed, and the dedicated `deb` method shares the dpkg slot with a
  dpkg-based native manager (including Termux's `pkg`), so `--jobs` cannot run
  two pacman or dpkg mutations concurrently. `pacstall` installs through
  apt/dpkg and now takes the same dpkg slot instead of running unlocked.
  Explicit manager kinds (`apt`, `pacman`, `dnf`, `winget`, ...) derive the
  slot from their physical database too; previously only `native` was
  serialized, so two `apt` candidates could run concurrently. AUR helper
  aliases (`paru`, `yay`) also count as pacman in cross-root checks, so a
  record written through an alias conflicts with a native pacman record.
- `undo` now releases only records the snapshot's schema owns. When another
  schema added a tool after the snapshot and the original schema wrote state
  last, the last-writer `SchemaPath` matched and `undo` could remove the other
  project's tool. The per-tool `owner_schema_path` now decides: foreign records
  are preserved with a warning, and `undo --format json` lists them under
  `preserved`. Records without a stored owner are not removed. A first-install
  snapshot without schema identity falls back to the current last writer
  instead of treating every addition as removable.
- Resolve OpenWrt 25.12 and later to the new `openwrt` (apk) clan instead of
  `opkg`, which no longer exists there. OpenWrt 24.10 and older keep the
  legacy `opkg` clan, and `distro_family` treats `openwrt` and `opkg` as
  aliases for the same lineage.
- Observe opkg installed state from `opkg status` output instead of its exit
  code. `opkg status` exits 0 for an absent package, so OpenWrt 24.10 could
  report every package as installed and skip the install; empty output is
  absence and unknown or malformed output fails closed.
- Sync Void's xbps repository index before the availability probe and probe
  `xbps-install` as the manager binary. A fresh Void rootfs previously skipped
  the package as not found.
- Report the native adapter as unavailable when the resolved clan has no
  manager binary on PATH. A minimal BusyBox host previously showed the native
  method as ready and a dry run claimed it would install.
- Reject `entrypoints` keys that are not bare filenames during validation,
  `why` and planning, instead of after downloading and extracting the archive.
  Distribution overrides follow the same rule; the message names the offending
  key.
- `--profile` now accepts a comma-separated list of tags as a union for
  `install`, `update` and `graph` (trimmed, case-insensitive, duplicates
  ignored). A list containing an unknown tag, or only separators, is rejected
  with the unmatched value; the help text no longer implies a single tag.
- Argument-count mistakes (for example `depengine import` or `depengine why
  fd extra`) now print `error:`, the command's usage line and its examples,
  then exit 2 instead of leaking Cobra's bare message and exit 1. Runtime
  failures keep their existing codes.
- `depengine init` without `--add` now writes an empty `[tools]` table with
  commented examples instead of fictional `tool1`/`tool2` entries. The
  confirmation says no tools are declared yet and points at editing `[tools]`
  and previewing with `install --dry-run`, so `validate` and a dry run no
  longer look like success for a scaffold that installs nothing.
- Take a cross-root `host.mutations.lock` in the per-user configuration
  directory before the legacy temp-root lock. Two CLI processes with different
  `TMPDIR` values and different state roots now serialize their registry
  reads and publications instead of racing, while the legacy temp lock keeps
  coordination with older clients that share `TMPDIR`. Failure to acquire the
  shared config-directory lock blocks the mutation rather than falling back.
- Report a dpkg package that is present but not fully installed
  (`half-configured`, `unpacked`, `half-installed`, pending triggers, or
  requiring reinstallation) with its dpkg status and a repair path
  (`dpkg --configure -a` or `apt-get install -f`) instead of only "package
  status is incomplete or unsupported". A failed `postinst` otherwise left the
  operator with an install that failed closed and no next step; found by the
  042 real apt/dpkg comparison against metapac.
- Refuse to infer a pinned HTTP/GitHub archive's identity from presence: a
  tracked archive with a missing or unresolved recorded checksum is no longer
  relabeled as a newly pinned artifact, an external payload with declared
  entrypoints is not adopted, and a pinned archive without entrypoints is a
  terminal declaration error before download with `unknown` observation.
  `why` reports `artifact_provenance_conflict`, and lock resolution reports
  `invalid_declaration`, for the same conditions.
- Report a durable unresolved installer entry in `depengine why` (and `why
  --all`) instead of presenting candidates as runnable: every candidate is
  now `failed` with reason `install_attempt_unresolved`, and the detail names
  the blocked method, start time and the `forget` release. Install refuses
  before candidate evaluation, so the old explanation contradicted the command
  it was explaining.
- Persist the ordinary installer-entry boundary before the first before-install
  hook that will run, not only before the adapter. A hook is arbitrary code, so
  a failed install or hook now leaves an unresolved attempt that blocks retry
  until `forget` instead of silently re-running the hook. Once a before-hook has
  run, a later failure in that candidate, including a failed prerequisite, is
  terminal instead of trying another method whose own before-hook could mutate
  the host again. Before-upgrade hooks get the same boundary; the replacement
  WAL adopts and releases that marker in the same save that persists the WAL,
  so a crash after WAL creation cannot block its own recovery. Preparation
  journals keep their existing boundary.
- Point the `audit` install, upgrade and repair remediation at inspection and
  `forget` when an unresolved installer entry exists, instead of telling the
  operator to run an operation that the same report says is blocked (missing,
  outdated and broken rows share one guard); stop rendering `npm/npm` when a
  recorded attempt's method and kind are equal. Found by the 035 real
  mutate-then-fail npm comparison against metapac.
- Surface an unresolved installer entry in `audit` as
  `E_INSTALL_ATTEMPT_UNRESOLVED` with the method, start time and the `forget`
  remediation. A killed installer could block future installs while inventory
  looked clean, and only a later install failure revealed it.
- Fail closed when another live state root tracks the same declared package at a
  version depengine cannot prove equal: an install or upgrade with an unknown,
  channel (`latest`) or missing version on either side now refuses instead of
  assuming compatibility, because it cannot know whether the shared package
  would change. Equal concrete versions still share. Native batch planning
  defers to that serial refusal rather than mutating inside a shared batch
  command. `why` reports the same conflict as `cross_state_conflict` instead of
  presenting the candidate as runnable. Read-only registry queries (including
  `remove --dry-run` and `why`) no longer create `$XDG_CONFIG_HOME/depengine`.
- Refuse an install or upgrade that would replace a package another live state
  root tracks at a different concrete version, revalidating that root's state
  file and naming both versions and roots. Unknown or equal versions keep the
  previous behavior. Verified with a real npm two-root, two-version loopback
  probe (23/23): replacement refused in dry-run and install, equal versions
  shared, removal still waiting for the other root's release (031). The
  cross-state removal check also covers `undo`, which fails before adapter
  lookup and leaves the tracked record intact.
- Refuse a removal while another live depengine state root tracks the same
  declared method kind and package. Successful state writes publish a durable per-user
  resource index under `$XDG_CONFIG_HOME/depengine` (legacy temp index read as
  fallback); a removal trusts an entry only after that root's
  state file still loads and still contains the package, names the conflicting
  root and schema, and leaves the package and state untouched. Verified with a
  real npm two-root loopback probe (32/32); a different `XDG_CONFIG_HOME` or another OS user
  remains a documented blind spot, never proof of disjointness (030).
- Record which schema created each tracking record (`owner_schema_path`) and use
  it as provenance, not ownership: `remove --all --schema` only targets records
  that schema created, preserving and reporting other projects' records and
  legacy-unassigned ones; an explicit removal under a schema refuses a record
  owned by another schema unless that schema declares the tool. Install-only
  provenance means a satisfied observation never acquires a record. This scopes
  records inside one state root; the live cross-root refusal is delivery 030,
  and neither replaces the ADR-010 ledger. `audit` warns with
  `W_OWNERSHIP_FOREIGN_SCHEMA` when a tracked record was created by another
  schema, before an operator runs a scoped bulk removal.
- Make `status --json` on an empty state emit exactly one versioned envelope
  with `data: []` instead of nothing, keeping the human message on stderr and
  exit 0 so machine consumers can distinguish empty state from a failed capture.
- Treat an undeclared tool in `check` as a usage error: exit 2 with the
  available tool names instead of exit 1, which stays reserved for a declared
  tool that does not satisfy its desired state. `--json` now emits an
  `E_TOOL_NOT_FOUND` envelope, and nothing observes the host for a mistyped name.
- Refuse to relabel a satisfied HTTP/GitHub **archive** installation when the
  tracked record was installed from a different pinned checksum. Presence is
  not evidence of extracted bytes, so the tool fails with both artifact
  identities instead of rewriting state with a provenance it never verified;
  unchanged checksums stay idempotent and raw files keep byte verification.
  Hermetic executor regressions cover refusal, state preservation and the
  comparability exclusions (028).
- Add a first-class `rustup` method for Rust toolchains: `pkg` is the toolchain
  selector and `profile` only affects the install invocation. Observation
  matches the declared selector (a dated nightly never satisfies `nightly`),
  installs pass `--no-self-update`, and removal uninstalls exactly that
  toolchain. A real isolated rustup probe passed 29/29 checks (027).
- **Safety research 024 (2026-11-22):** Reproduced an independent-state ownership
  gap with real npm: different `XDG_STATE_HOME` roots sharing one npm prefix
  can remove a package still tracked by another state. Two schemas in one
  shared state root remain blocked by delivery 023. Added a reproducible
  30-assertion experiment and ADR-010 design gate; no production code changed.
- Block destructive operations on a tracked package target when another
  logical tool in the same state declares the same method kind and package,
  including an externally observed alias. Remove, dry-run, undo and upgrade
  now refuse the collision without altering state. A real npm two-name / one-
  package regression passes 21/21; this is not cross-manager resource
  ownership enforcement (023).
- Distinguish externally preexisting packages from depengine-installed ones:
  persist `observed_only` for a satisfied but previously untracked tool, show
  `observed` in status and a warning in audit, and block remove/undo/upgrade,
  implicit repair and native batch mutation. `forget` only clears the local
  observation. Legacy state without provenance cannot be reclassified safely.
  Verified with a real npm local prefix and loopback registry (022).
- Persist an ordinary installer-entry marker before invoking a tracked
  external manager. On crash or unknown outcome, stop subsequent installs
  even if the manager lists the package: its lifecycle may be incomplete.
  `forget` explicitly releases the marker after operator inspection;
  successful verified installations atomically commit state and clear it.
  Reproduced with real npm interrupted during postinstall (021).
- Validate the real npm+pipx lifecycle with one logical tool, isolated local
  registries and both package managers executing actual install/remove:
  bidirectional preference-switch conflicts preserve tracked identity, while
  status, versions and removal remain consistent. The reproducible 020 probe
  passed 41/41 checks twice; this is not a native-manager or crash-recovery test.
- Add a reproducible acceptance probe for real npm postinstall failure: a local
  package creates an external side effect, exits 42, and depengine stops without
  falling back to an eligible pipx method. No production code changed; native
  managers and other hosts remain unverified.
- Fix tool-wide exact-version requests with npm/pnpm/Yarn and legacy v1 locks:
  do not resolve an incompatible `latest` registry pin, clear old mutable pins,
  and refuse frozen stale pins. Skip native index sync and elevation preflight
  when the native method cannot satisfy the exact version. Validated with real
  npm in an isolated local registry/prefix; no native package install tested.
- Add an opt-in exact `version` requirement at tool level. Version-aware
  candidates receive the same requested version without mutating the declared
  schema; methods that cannot honor it are skipped, and conflicting method-local
  versions or entirely incapable selections fail validation. The static planner,
  `why`, install, status, and upgrade use the same projected candidate; legacy
  method-local versions retain their previous scope. No native version pinning
  or cross-manager migration is implied.
- Stop implicit method migration/coexistence when a tracked installation would
  be handled by another method or a different labeled candidate. A preference
  change now fails before source preparation, lifecycle hooks, prerequisites,
  or installation, preserving the tracked origin. Unavailable alternatives may
  still fall back to the tracked method. Native batch planning respects the
  same boundary, and `why` reports the conflict with a stable reason code.
- Stop cross-manager fallback after an `InstallResolved` error with unknown
  external effects, including native batch failures and unverifiable batch
  members. Only explicitly proven pre-entry failures without earlier mutating
  hooks/prerequisites/source transactions may retry; read-only availability and
  resolution fallback remains. This intentionally tightens historical fallback
  semantics to prevent partial installations being duplicated across managers.
- Add an append-only mutation journal (`journal.jsonl` next to `state.json`)
  recording install/remove/upgrade/update/undo outcomes with trace id,
  elevation decision, effective schema hash, and resolved identity. Entries are
  redacted, written under a dedicated lock, rotated at 8 MiB, and queried with
  `depengine journal --tool/--command/--result/--since/--until/--limit`.
  Rotation replaces the previous `journal.jsonl.1` generation, queries hold the
  shared journal lock while reading both generations, records with an unknown
  `format_version` are skipped, and `--command`/`--result` values outside the
  documented vocabulary fail instead of silently matching nothing.
- Make strict schema-shape errors actionable: each line now carries the TOML
  `line:column`, a `did you mean` suggestion for unknown fields (`tagz` →
  `tags`), a minimal valid example for the failing location, and a
  `docs/schema-reference.md` anchor. Applies to `validate`, `install --dry-run`,
  and every other parse path, including recipes parsed from bytes.
- Expose the planned install argv and elevation decision in `install --dry-run`.
  Resolved plans carry a non-executable `preview` argv, never executable
  `command`, so the capability gate is unchanged, and mutating steps report
  `elevation` as `none`, `required`, or `unknown`. Native, Chocolatey, and
  HTTP-backed adapters fill it; other adapters keep the explicit unknown.
- Add `depengine explain [term...]`: offline vocabulary for schema fields,
  installation methods, and the `validate`/resolver error codes, with the valid
  form, a minimal example, and the document anchor. `why` no longer accepts
  `explain` as an alias. The generated JSON Schema now documents every `tool`,
  `condition`, `defaults`, `manifest`, and `secret_ref` field plus each method
  kind, which also improves editor completion.
- Add `depengine tutorial`: a guided, read-only tour that creates a disposable
  project, walks `validate`/`why`/`update --dry-run`/`install --dry-run` with
  explanations, and removes the directory. `--keep` preserves it and `--json`
  exposes the steps under the machine-output envelope.
- Make CLI localization explicitly opt-in through `DEPENGINE_LANG` and stop
  deriving the interface language from POSIX locale variables. Only command
  summaries are localized; flags, errors and logs stay English, and the
  coverage contract is documented.
- Add `depengine init --from-state [path]` and `--from-manifest [path]` to adopt
  tools that are already installed or declared in the personal manifest.
  Adoption merges into an existing schema without rewriting declared tools,
  supports `--dry-run`, and leaves TODO comments where the source lacks enough
  detail to declare a method.
- Add `depengine audit`: one read-only report reconciling the effective schema,
  layer merge, lockfile and tracked state/host identity. Each divergence carries
  a remediation, `--strict` turns warnings into a failing gate, and `--json`
  exposes the findings under the machine-output envelope.
- Serialize installs that target the same package manager when `--jobs` is
  greater than one, so the parallel fallback path cannot turn a valid plan into
  `apt-get`/`pacman` lock contention. Installs for different managers still run
  concurrently.
- Emit one versioned machine-output envelope (`version`, `command`, `data`)
  from every command that produces machine-readable output, and give
  `update`, `undo`, `forget`, `bundle export`, `validate`, `check`, `remove`,
  and `diff` the same `--format text|json` / `--json` surface. Payloads that
  were previously top-level JSON objects or arrays now live under `data`; the
  envelope version is documented in the compatibility contract.
- Add artifact bundle export and frozen install support for locked HTTP/GitHub
  payloads with literal SHA-256 checksums; signature-backed artifacts and
  package-manager dependency graphs remain outside the offline bundle boundary.
- Use complete inventories for Flatpak applications, Homebrew casks, and APM
  packages so failed queries remain Unknown; malformed APM rows are Broken.
- Enumerate Scoop's documented full installed-package table instead of treating
  `scoop list <query>` as exact or `--global` as a scope filter; observed scope
  now comes from its inventory marker. Chocolatey inventory is explicitly
  local-only on both supported major versions, with no remote-query fallback.
- Treat failed container image probes as unknown rather than absence. For a
  completed nonzero digest/platform inspect, use repository-filtered image
  inventory and exact digest comparison to distinguish absence from an
  unverified installed image; process/wait failures preserve their reasons and
  do not trigger fallback probes.

- Carry catalog-layer inert-tool warnings through project loading to CLI
  consumers such as `why`, `graph`, `install`, and status; keep `validate`'s
  structured text/JSON output and `why`'s tool filter consistent without
  changing exit codes.
- Validate Windows Registry string types and empty values before decoding; registry
  access failures now remain errors instead of being reported as an absent MSI.
- Resolve catalog recipes for the effective `requires` closure even when
  project and manifest roots have no catalog recipe of their own. Local tools
  can now reach catalog-backed helpers and their transitive dependencies.
- Keep catalog recipe specialization on the exact bytes read by `Lookup`, so
  replacing or removing a recipe cannot combine a stale digest with new
  content. A later lookup observes recipe drift, which frozen lock validation
  rejects.
- Add `depengine import <recipe.toml>`: preview and validate a recipe before
  writing it into the first catalog root. Import rejects lifecycle hooks,
  command-typed fields and plans that require arbitrary code, requires a
  checksum or `checksum_secret_ref` for downloaded artifacts, flags
  `sha256:auto` as trust-on-first-use, and warns about unverified origins. The
  preview prints the canonical digest lock v2 will pin, and the recipe is
  written atomically as authored.
- Add phase-isolated `why`/`graph` benchmarks and 100-tool graph coverage to
  document diagnostic costs at 100/1,000/5,000 tools; this changes no runtime
  behavior or output.
- Enforce the declarative-only recipe rule at catalog lookup, not only at
  import: a recipe with a lifecycle hook, a command-typed field or a plan that
  requires arbitrary code fails closed when resolved, using the same
  `PlanRequiresArbitraryCode` predicate as the execution gate. Manually placing
  a recipe in a catalog root can no longer bypass the import validator.
- Replace `SortGraph`'s per-level full scan of remaining nodes with a zero
  in-degree frontier. Deep graphs no longer pay O(nodes × depth) map lookups:
  scheduling drops 2.7×–23.7× and `Analyze` 1.7×–11.2× on the 1,000/5,000-node,
  fan-in 5/20 benchmarks, with an oracle test proving identical levels and
  cycle reports. Output formats and exit codes are unchanged.
- Make provenance a catalog-layer contract instead of optional diagnostics:
  `why --fields` now reports the winning catalog recipe (root index, root path,
  recipe path, content digest), every field's effective origin (`catalog`,
  `manifest`, `schema` or `both`), the values each layer declared and which
  layers were overridden, the selected candidate, and what a catalog update
  would still change. Origins survive multi-layer merges, so a field inherited
  from the catalog is no longer relabelled after passing through a later layer.
- `why --json` emits the documented audit object (`tool`, `recipe`,
  `field_provenance`, `catalog_update`, `candidates`, `selected`) instead of a
  bare attempt array. Candidates carry a stable `reason_code`
  (`when_not_matched`, `no_adapter`, `package_not_found`, ...) so consumers stop
  parsing human text; secret references stay redacted.
- Reject host placeholders in method order selectors (`defaults.method_prefer`,
  the `defaults.method_order` compatibility alias, and tool-level
  `method_prefer`/`method_only`) before schema expansion. Expanding a host fact
  there made candidate order, v1 pin keys, and `MethodsHash` depend on the
  parsing host, violating the host-independent candidate sequence contract.
  Selectors must be literal; use candidate `when` conditions for host
  selection. This also resolves the ADR-008 catalog prerequisite.
- `http` and `github` reject installer-script payloads (`.sh`, `.bash`,
  `.zsh`, `.ksh`, `.ps1`, `.psm1`, `.bat`, `.cmd`) with an actionable
  diagnostic instead of downloading the script text as a tool binary. The
  documented re-expression boundary remains the supported path.
- Slim the arbitrary-code gate for registered method kinds: it reads the arbitrary-code operation bit of the validated candidate plan directly instead of re-running the adapter capability check and a second capability derivation per candidate (~58-61% of the gate's marginal planning cost on enumerated schemas, no behavior change). A permanent characterization matrix pins equivalence with the previous gate, including unregistered kinds and requirement-failing candidates.
- For Git recipes that retain the clone root, observe the checked-out commit itself and use it for revision drift/recovery; keep opaque artifacts and managed-path outputs presence-only.
- Schedule the existing adversarial validation CLI replay on macOS, Windows Git Bash, FreeBSD, OpenBSD, and NetBSD CI jobs; target-platform execution is reported by those runs.
- After a successful adapter install, verify its exact resolved target before recording state or running post-install hooks; non-satisfied observations fail terminally and leave preparation WAL unresolved rather than retrying or rolling back. Preserve only observed/resolved release versions in durable state.
- Disable Homebrew auto-update on the package-install child process when a resolved locked tap revision is present, preserving Brew source revision preflight without pinning formula content, dependencies, or artifacts.
- Reject ambiguous `pkg` as a global native method alias while preserving clan-scoped `pkg_overrides` and explicitly disambiguated manager names; normalize MacPorts category-qualified requests against bare inventory entries and fail closed on incomplete observation output.
- Track the configured asdf mise backend in resolved source identity and verify observations within that backend namespace.
- Move the complete host-fact gathering boundary, including the deprecated `DEPENGINE_DETECT_SCRIPT` override, into `internal/platform`; document explicit retirement gates for that override and for legacy lock v1 compatibility.
- `depengine update` writes a complete v2 lock, including delegated entries
  for supported native methods without a version pin. It does not fall back
  to v1: if the complete v2 projection cannot be built, the existing lock is
  left unchanged. Existing v1 locks remain readable. Tests cover `why`'s
  effective native package formatting.
- Clarify trust warnings for automatic checksums: unsigned sidecars verify artifact integrity but do not authenticate the hash source; GPG-authenticated sidecars are classified separately. `why` filters schema warnings to its selected tool; other project commands retain relevant diagnostics.
- Validate effective GitHub distribution integrity after schema/manifest merge while preserving `validate --format json`; classify detached-signature verification failures as terminal, compute preflight elevation only from host-compatible methods and their effective privileged targets.
- Allow explicitly opted-in Windows `.exe` GitHub/HTTP assets as raw payloads only; installer execution remains fail-closed.
- Package-manager Observe probes for npm, Bun, pipx, pnpm, Yarn, Composer, uv, and Gem distinguish confirmed presence or absence from unknown or broken CLI output, preserving reported installed versions on drift.
- Pin golangci-lint v2.14.0 in CI for Go 1.27 export-data compatibility, verified against Go 1.27.2.
- Rehydrate transient target architecture and OS from current host facts when resolving state-restored candidates for removal or undo; do not persist host-specific selection metadata.
- Lock and state saves use exclusive replacement files and enforce exclusive open state handles; preparation commits snapshot caller-owned tool state. Cancellation reports include every remaining planned root/dependency outcome, and resolved-upgrade summaries count their result.
- Normalize elevated archive payload modes with a BSD-compatible `chmod` path argument; resolve npm JSON string or single-item array responses while rejecting ambiguous values, and configure cross-platform smoke images for legacy lock resolution.
- Redact sensitive output for direct and empty-environment subprocess calls.
- Drain external TAR decoder stdout after the end marker within the existing bounded, context-aware trailer policy.
- Expand native `{arch}` and `{os}` placeholders in GitHub `repo` + `asset` configuration fields while preserving `{arch_any}` and `{os_any}` asset-match tokens.
- Archive installs fail closed on rollback/launcher failures while post-commit backup/staging cleanup is warning-only; elevated payload trees normalize owner uid 0 without dereferencing symlinks, keep inner modes, and set the root mode to 0755.
- Standalone `.bz2` extraction now honors the archive expanded-byte limit and context cancellation before installing decompressed output.
- HTTP artifact downloads use the bounded in-process backend with a configurable 4 GiB default ingress limit before cache storage; the curl/Wget backends were removed because their available size controls are not reliably per-file streaming limits.
- Serialize concurrent hook and source-preparation progress output and include the owning tool name.
- Detached GPG signatures now require an explicit `signing_key`; verification rejects missing signer identity instead of trusting any key in the ambient keyring.

- Add dedicated `deb` method for verified package download and dpkg install/query/removal using recorded package, version, and architecture identity.
- Keep generic HTTP/GitHub `.deb` install lifecycles rejected; only dedicated `deb` owns package identity and removal.
- Parse labeled `dpkg-deb` metadata without losing epoch versions, and refuse removal without a recorded package version.
- Reject unsafe HTTP/GitHub `binary` paths before planning or filesystem access.
- Persist HTTP archive payload ownership in state and in a payload-local ownership marker; replacement/removal requires both durable ownership intent and matching filesystem evidence, and arbitrary `extract_to` paths are never treated as exclusive.
- Route Scoop package lifecycle and bucket source operations through one Scoop-local semantic runtime boundary; official CLI decoding is runtime-owned and capability checks precede requested mutations, without changing manifest method identity.
- Report global tool and method timeout failures with the correct timeout scope and configured duration.
- Replacement recovery now reconstructs host-specialized candidate intent and pins it to the persisted immutable plan before observing or mutating the host; retries resolve method-scoped removal credentials and use the same timeout, environment omission, and elevation safeguards.
- Upgrade replacement now requires and clones the discovery-time tracked state, then compares it with durable state under lock before writing replacement WAL or removing the old installation. The previous method is resolved by `config.FindMethodCandidate` using its exact configured kind and label.
- Lock migration no longer treats matching `MethodsHash` values as proof that a historical v1 checksum belongs to a newly resolved artifact. Checksum carry-forward is limited to an exact artifact match in a prior v2 projection.
- Profiled v2 updates refresh retained entries when method or source metadata is missing or drifted, parse source keys without truncating slash-containing tool names, and build projections through `lock.NewUniversal`.
- SBOM version selection prefers installed state, then a matching-method immutable v2 projection entry, then an explicit v1 pin. A missing lock remains optional; malformed or unreadable lockfiles fail export. Unknown versions export as `0.0.0`.
- Status and SBOM now surface malformed, unsupported, and unreadable lockfile errors instead of silently treating them as absent. A missing lock remains optional.
- Non-frozen installs resolve legacy lock identity before execution, fail if resolution fails, and persist that same preflight identity instead of resolving mutable selectors again after installation.
- State-tracked upgrades persist exact resource claims with replacement intent, atomically commit verified installed state and ownership while retaining the replacement WAL for hook recovery, and persist a boundary before the after-upgrade hook so uncertain hook outcomes are never blindly replayed.
- GitHub release assets retain declared checksum and detached-signature metadata through resolution and fail verification before extraction or installation mutates the payload, including after a checksum-triggered cache refetch.
- When the home and XDG storage bases are unavailable, state and download cache use a per-user fallback instead of shared or relative paths: a private system-temp root on Unix (owner-only directories and files, with ownership/permission checks) or the OS-provided per-user cache directory on Windows and other platforms (trusting the OS-managed user ACL). Resolution fails closed when the fallback cannot be resolved or secured.
- Debian/Termux dpkg-backed native package checks now use structured status records and a healthy `dpkg` sentinel. Unknown, malformed, or ambiguous inventory fails closed without authorizing install or batch selection; this proves package presence only and does not infer an immutable package version.
- Fedora/SUSE RPM-backed lifecycle observation now uses strict C-locale query output plus an installed `filesystem` sentinel; ambiguous absence, diagnostics, malformed or unavailable databases, and process errors remain unknown/broken. No package version or lock-v2 identity is inferred.
- Add the ADR-008/ADR-009 recipe catalog: a project tool declared as `name = {}` resolves methods from `<catalog-root>/<name>.toml`, merged catalog → manifest → project. One file per name keeps lookup independent of catalog size; `--catalog`/`DEPENGINE_CATALOG` replace the default platform config root and `--no-catalog` disables the layer. Catalog-sourced tools pin a canonical recipe digest in lock v2, frozen validation fails closed on a missing or changed digest, a catalog tool is rejected against a v1 lock, and a project tool that resolves to no methods and no `requires` reports `W_INERT_TOOL`.
- Ship a read-only embedded fallback for `golang` only and publish the opt-in `recipes/` library. The embedded source stays last when `--catalog` replaces filesystem roots, `--no-catalog` disables both, `doctor` reports it as `builtin (embedded, present)`, and v2 locks pin its canonical digest. The library now covers native, AUR, Cargo, Go, npm/pnpm/Bun, pipx/uv, RubyGems, Composer, Flatpak, Snap, AppImage, GitHub Releases and HTTP methods without duplicate entries per recipe; `nvim` stays opt-in because the depengine executable is not a catalog recipe.
- Add `depengine self update`, driven by an embedded project-schema recipe (public copy in `recipes/depengine.toml.example`), which resolves the source and revision, expands `{version}` in the recipe build command, verifies the result, and replaces the running executable with a same-directory atomic rename. `--check` reports whether the running VCS revision is behind; `--ref`, `--repo`, `--bin-dir` and `--recipe` control the source, destination and recipe. Git upgrades now quarantine a tracked target as `<target>.depengine-old` and restore it when the replacement fails to build, install, or verify, instead of deleting the old installation first. Single-file Git artifacts are also staged and renamed atomically.
- Make `when` condition semantics explicit: `kernel_min`/`kernel_max` are inclusive bounds while `kernel` stays exact, `libc` compares the detected family token rather than a version, and `is_wsl`/`is_container` distinguish a conclusive negative from an inconclusive probe. `is_wsl = false` and `is_container = false` no longer match a host whose detection failed, `{is_wsl}`/`{is_container}` expand to `unknown` there, `why` reports the first rejecting dimension, and `validate` warns with `W_AMBIGUOUS_CONDITION` for ranges written as exact values, versioned libc values and inverted min/max pairs. `schema_version` stays 1 with no parser alias.
