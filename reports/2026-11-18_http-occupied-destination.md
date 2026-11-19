# HTTP explicit destination: occupied paths and missing ancestors

Tracking: `dep-fv6` (HTTP installed identity) and the evidence prerequisite for
`dep-vd0` (physical ownership claims).

## Reproduced

`observeExplicitHTTPFile` returned `PresenceAbsent` when `Lstat` found an
existing directory at the expected binary file path. It also returned absent
when `root` itself was missing below a dangling symlink ancestor, because the
original check inspected only the immediately configured parent. Neither
observation proves that installation can safely create the target.

## Resolution

- Existing non-regular binary destinations now produce `PresenceBroken`.
- A missing binary triggers inspection of the entire parent chain until an
  existing directory is found. Inaccessible parents, non-directories and
  unresolved symlinks return `PresenceUnknown` rather than absent.
- An ordinary missing nested directory under a valid ancestor remains absent.
- `Check` stays a boolean compatibility probe; `Observe` carries the
  authoritative presence classification.

## Validation

`TestHTTPObserveDestinationEvidence` reproduced the existing-directory defect
before the fix; it covers directory-at-target, nested dangling parent and
missing nested directories afterward. `TestFrozenHTTPOccupiedBinaryDoesNotDownload`
uses the real CLI, an HTTP test server and a v2 frozen lock to confirm rejection
without network requests, destination mutation or a tracked installation.

## Boundary

This does not prove file ownership, canonicalize physical resources across
adapters, or serialize a multi-project host transaction. Valid symlinked
parents can still be changed concurrently. A global claims ledger must not
infer ownership from this presence result alone.
