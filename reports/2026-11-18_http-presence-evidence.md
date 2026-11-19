# HTTP installation-target observation: failure classification

Scope: dep-vd0 (physical-resource evidence precondition), dep-fv6 (HTTP observation).

## Reproduced defect

`HTTPAdapter.Observe` used `!Check` as proof of `PresenceAbsent` for a
configured file destination. `Check` is boolean, so a failed filesystem probe
(e.g. `ENOTDIR`) and a dangling symlink were indistinguishable from a missing
installation. This could cause install to attempt a mutation despite an
uninspectable or physically occupied destination.

## Correction

`observeExplicitHTTPFile` reuses the same destination configuration as
`Check`, but inspects it with `Lstat` and, for symlinks, `Stat`. Only genuine
absence yields `absent`. Other inspection errors yield `unknown`; an
unresolvable symlink occupying the final target yields `broken`. The old
boolean `Check` contract is preserved and delegates known destinations to the
shared helper. PATH-only and archive entrypoint probes are unchanged.

## Verification

- Original version failed `TestHTTPObserveDestinationEvidence` on a
  non-directory parent, returning `absent` instead of `unknown`.
- Fixed test covers ordinary absence, present file, `ENOTDIR` and a broken
  symlink; it passed in this checkout.
- `TestFrozenHTTPUnknownDestinationDoesNotDownload` checks that a real frozen
  CLI install refuses the uninspectable destination before any HTTP request,
  without recording an installation in global state.

## Limits

This is not an adapter physical-identity protocol or an ownership ledger. A
successfully inspected file does not prove who installed it. A symlink resolving
to a regular file can still be replaced concurrently. PATH-only methods,
archive entrypoints, existing directories and other adapters require separate
coverage. It does not serialize cross-project host mutation or change state v5.
