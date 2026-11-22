# ADR-001: Lockfile as immutable-resolution projection of the resolved plan

- Status: accepted and implemented (2026-09)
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
- Managers without stable resolution project explicitly as `unavailable`;
  universal document generation fails instead of emitting partial pins.
- The projection never stores credentials: URL userinfo and sensitive query
  parameters are stripped, manual serialization is defensively redacted, and
  credential-bearing persisted identity is rejected on read.
- The projection/document is versioned and rejects unknown versions.
  `VerifyResolvedPlanAgainstLock` rejects identity, requested-intent, and
  tool-set drift against an immutable `LockDocument`.
- Persisted lock v2 embeds the validated projection. To generate a v2
  document, `update` resolves selected candidates through the executor's
  read-only `AdapterV2` plan-resolution path. It writes only when every selected
  plan is immutable and the document covers every non-virtual tool in the
  current whole-schema install closure. Coverage is checked against that closure
  rather than inferred from the previous lock version.
  - A `--profile` run over a v1 lock refreshes that profile's v1 pins instead of
    persisting a partial projection.
  - A profiled run over v2 may retain immutable entries for omitted tools still
    in the closure and drops entries for removed tools. It fails without
    rewriting the lock if a newly added out-of-profile tool has no retained
    entry.
  - `install`, `status`, and `upgrade` use the v2 `LockDocument` as the
    resolved-identity authority. Compatibility pins do not override it.
- `MethodsHash` and `SourceHash` retain requested method/source identity for
  frozen-intent validation and update drift detection. They do not resolve or
  supply the v2 concrete target; that identity comes from `LockDocument`.
  `MethodsHash` identifies candidate kind/label intent, not a source URL or
  artifact. In particular, equal v1 `MethodsHash` values do not prove that a
  historical HTTP checksum belongs to the newly resolved artifact. Migration
  therefore never carries an unverifiable v1 checksum into the v2 projection;
  checksum carry-forward is limited to an exact artifact-configuration match
  in an existing v2 projection.
- A retained v2 entry is refreshed when method metadata is absent or differs,
  or when its source metadata is absent, changed, or removed. Source keys are
  split from the right so slash-containing tool names remain unambiguous.
  `update` constructs v2 locks with `lock.NewUniversal`, which validates the
  projection while carrying optional v1 compatibility payloads without making
  those payloads authoritative.
- Lock v1 remains readable for compatibility and retains only its documented
  method-specific guarantees. A successful whole-schema `update` is the explicit
  resolution operation that migrates a readable v1 lock to v2; ordinary reads,
  install, status, and frozen validation do not silently migrate it. Any future
  format-only conversion must be representation-only.
- A format-v1 freeze review alone does not retire the lock v1
  reader/application path (`ResolveLegacyV1`, `ApplyLegacyV1`, or v1 frozen
  validation). Removal requires the compatibility policy to drop v1 inputs for
  a designated incompatible release after its documented deprecation window.
  The separate writer/preservation gate is reached when profiled updates can
  either produce a complete v2 projection or fail and require a whole-schema
  update. Do not extend v1 selector coverage.

## Operational boundary

Adapters that do not expose a concrete identity remain usable without a frozen
v2 lock, but they cannot produce one: update fails closed instead of persisting
an incomplete projection. Exact package pins still do not lock transitive
registry dependency graphs. Git-backed Brew/Scoop sources with explicit URLs
require a concrete local HEAD revision; frozen replay verifies that revision
before package installation. Signing-key trust is not inferred or serialized
unless an adapter supplies an operational trust identity.
