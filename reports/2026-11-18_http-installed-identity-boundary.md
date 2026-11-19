# Installed HTTP identity, a precondition for global claims

Scope: `dep-fv6` and the observation-evidence prerequisite of `dep-vd0`.

## Confirmed reproduction

Two schemas request `rust` through HTTP using different URLs and literal
SHA-256 pins. Both have valid independent v2 locks. When the installed raw
file matches A but differs from B, the old HTTP observation reported `present`
with only the logical package name. This allowed `already` for B and could
relabel the global tool state without changing bytes.

The new tests reproduce that behavior at the HTTP observation boundary and
through `update` + `install --frozen-lockfile` in two schemas. The exact
installed raw file is hashed when the method supplies a literal checksum
and a known physical target. A mismatch is `broken`; a pinned PATH-only raw
binary is `unknown`. The executor projects the *resolved* HTTP/GitHub
artifact into observation so a v2 lock's concrete checksum is not bypassed
by an unresolved method selector. All-failed runs preserve the previous
`State.SchemaPath` while retaining the existing state-save/error contract.

## Deliberate limitations

- No new ownership rights are inferred from a matching digest. An equal
  binary may still be owned by a different package manager or project.
- Archive digests do not authenticate extracted binaries. Archive observation
  remains presence-only until ownership/manifest evidence is designed.
- `*:auto` and unpinned installs remain bounded by their existing presence
  semantics unless a literal digest is available in the resolved plan.
- Independent schemas still have no durable claims ledger or global host
  transaction. `dep-vd0` remains open.
- Concurrent replacement between file hash and state write is not closed
  by this read-only check. A global resource transaction is still needed.

## Tests

- `TestHTTPObservePinnedRawPayloadRejectsWrongInstalledBytes`
- `TestHTTPObservePinnedPATHRawPayloadIsUnknown`
- `TestHTTPObserveArchiveChecksumNotComparedToEntrypoint`
- `TestMethodForResolvedTargetPinsHTTPObservationAndState`
- `TestFrozenMultiSchemaHTTPDoesNotRelabelWrongInstalledArtifact`

No host-level package installs or removals occur in these tests.
