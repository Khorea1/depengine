# ADR-001: Lockfile as immutable-resolution projection of the resolved plan

- Status: accepted and implemented (2026-09); amended 2026-11 with delegated
  entries for methods that cannot expose immutable identity
- Origin: implementation working notes, condensed into this ADR

## Context

The lock resolver pinned release/artifact placeholders and checksums, while
package-manager, language-manager, Git branch, container tag, and
version-manager installs stayed unpinned. User-facing language still promised
"same tools, same versions".

## Decision

The lockfile is the immutable-resolution projection of `ResolvedInstallPlan`:

- The adapter-neutral `LockProjection` captures concrete version/revision/
  digest, source/registry, artifact URL/path plus checksum and
  checksum/signature verification metadata, scope/environment, and target
  identity. New projections also retain the normalized *requested* version
  intent, so a manifest branch/tag/constraint/channel change cannot hide
  behind an accidentally identical concrete resolution.
- Lock generation is pure: `ProjectLock`/`BuildLockDocument` project over
  already-resolved plans without execution, network access, or mutation.
  Document bytes are invariant to input-plan order.
- Managers whose contract cannot expose a stable concrete identity project as
  `delegated`: the entry records the method, package, requested intent, and
  declaration identity, and leaves version selection to that method. Delegation
  is derived from the method capability contract (`CapabilityImmutableLock`),
  never from a hard-coded method name. A plan that yields neither a pin nor a
  delegation is `unavailable` and fails document generation instead of emitting
  partial pins.
- The projection never stores credentials: URL userinfo and sensitive query
  parameters are stripped, manual serialization is defensively redacted, and
  credential-bearing persisted identity is rejected on read.
- The projection/document is versioned and rejects unknown versions.
  `VerifyResolvedPlanAgainstLock` rejects identity, requested-intent, and
  tool-set drift against an immutable `LockDocument`.
- Persisted lock v2 embeds the validated projection. To generate a v2
  document, `update` resolves selected candidates through the executor's
  read-only `AdapterV2` plan-resolution path. It writes only when every selected
  plan is either immutable or delegated and the document covers every
  non-virtual tool in the current whole-schema install closure. Coverage is
  checked against that closure rather than inferred from the previous lock
  version.
  - A `--profile` run without a readable v2 lock fails before candidate
    resolution and leaves the lock unchanged. A whole-schema update migrates v1.
  - A profiled run over v2 may retain entries for omitted tools still in the
    closure and drops entries for removed tools. It fails without rewriting the
    lock if a newly added out-of-profile tool has no retained entry.
  - `install`, `status`, and `upgrade` use the v2 `LockDocument` as the
    resolved-identity authority. Compatibility pins do not override it.
    Delegated entries replay their declared method. Status and upgrade do not
    treat an implicitly resolved version as a lock pin; explicit version
    requests remain subject to each adapter's observation capabilities.
- `MethodsHash` and `SourceHash` retain requested method/source identity for
  frozen-intent validation and update drift detection. They do not resolve or
  supply the v2 concrete target; that identity comes from `LockDocument`.
  `MethodsHash` identifies candidate kind/label/declaration-form intent, not a source URL or
  artifact. In particular, equal v1 `MethodsHash` values do not prove that a
  historical HTTP checksum belongs to the newly resolved artifact. Migration
  therefore never carries an unverifiable v1 checksum into the v2 projection;
  checksum carry-forward is limited to an exact artifact-configuration match
  in an existing v2 projection.
- A retained v2 entry is refreshed when method metadata is absent or differs,
  or when its source metadata is absent, changed, or removed. Source keys are
  split from the right so slash-containing tool names remain unambiguous.
  `update` constructs v2 locks with `lock.NewUniversal`, which validates the
  projection without copying v1 compatibility payloads. Older v2 locks with
  such payloads remain readable; only the projection is authoritative.
- Lock v1 remains readable for compatibility and retains only its documented
  method-specific guarantees. A successful whole-schema `update` is the explicit
  resolution operation that migrates a readable v1 lock to v2; ordinary reads,
  install, status, and frozen validation do not silently migrate it. Any future
  format-only conversion must be representation-only.
- A format-v1 freeze review alone does not retire the lock v1
  reader/application path (`ApplyLegacyV1` or v1 frozen
  validation). Removal requires the compatibility policy to drop v1 inputs for
  a designated incompatible release after its documented deprecation window.
  The separate profiled-update writer gate is met: `update` writes only v2.
  The install bootstrap/candidate writer is retired under decision 050: policy
  installation no longer publishes shared pins. Local recovery barriers remain;
  only explicit update writes project locks. Do not extend v1 selector coverage.
- Readers predating delegated entries reject their stability value even though
  the outer lock version remains v2. Frozen reads fail closed; older non-frozen
  commands may ignore or regenerate an unreadable lock. Use a reader that
  supports delegation rather than downgrading against such a lock.

## Operational boundary

Adapters that do not expose a concrete identity remain usable and produce a
complete v2 projection through delegated entries; they still cannot claim a
version pin. Update fails closed only when a plan produces neither an immutable
pin nor a valid delegation, so an incomplete projection is never persisted.
Exact package pins still do not lock transitive registry dependency graphs.
Git-backed Brew/Scoop sources with explicit URLs require a concrete local HEAD
revision; frozen replay verifies that revision before package installation.
Signing-key trust is not inferred or serialized unless an adapter supplies an
operational trust identity.
