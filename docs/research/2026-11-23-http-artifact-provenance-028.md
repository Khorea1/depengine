# Delivery 028 — Refuse archive relabeling without installed-byte evidence

**Date:** 2026-11-23 (America/Recife).
**Scope:** executor-side provenance guard for satisfied HTTP/GitHub archive
installs. No schema, adapter-interface or state-version change.

## Problem

An HTTP/GitHub archive candidate proves only that its destination exists. The
recipe's checksum covers the downloaded archive, not the extracted payload, so a
second schema (or an edited recipe) declaring the same tool name with a
different URL and checksum was reported `already installed` and the shared state
record was rewritten with the new artifact identity — without a single byte
changing on disk. Later inspection or removal then treats the old payload as
though it came from the new artifact.

Raw file installs were already covered: a known destination with a pinned
checksum is hashed during observation and mismatches are `broken`; a pinned raw
payload with no known destination is `unknown`. Archives were the remaining
case.

## Change

`internal/exec/run.go` adds `trackedArtifactConflictMessage`. While finishing a
satisfied candidate (`finishAlreadyInstalled`), depengine now refuses the tool
when all of the following hold:

- the candidate kind is `http` or `github` and the resolved plan carries a
  literal `<algorithm>:<hex>` artifact checksum;
- the tracked record says depengine owns the archive payload
  (`ArchivePayloadOwned`), i.e. it previously extracted an archive;
- the tracked record stores a literal checksum for that installation; and
- the two checksums differ.

The tool fails before any state write with a diagnostic naming both artifacts
and the explicit resolutions (`depengine remove` + reinstall, or manual removal
+ `depengine forget`). Anything less comparable keeps the previous behavior:
missing or `*:auto` checksums, records without archive ownership, external
`observed_only` records, and non-transport kinds are untouched. Raw files still
rely on byte verification rather than provenance.

## Evidence

Hermetic tests in `internal/exec/artifact_provenance_test.go`:

- `TestTrackedArtifactConflictRequiresComparableArchiveProvenance` covers the
  positive case and the six comparability exclusions, including naming both
  checksums in the diagnostic.
- `TestLiteralArtifactChecksumNormalizesOnlyConcretePins` covers case/space
  normalization and rejects empty, algorithm-only and `auto` values.
- `TestSatisfiedArchiveCannotBeRelabeledAsAnotherArtifact` runs the real
  executor with a tracked archive record and a resolved candidate pinning
  different bytes: status is `failed`, no install runs, and the persisted
  record still carries the old checksum.
- `TestSatisfiedArchiveWithSameArtifactStaysIdempotent` runs the same path with
  an unchanged checksum and still reports `already installed` with no install.

`go build ./...`, `go vet ./...`, `go test ./... -count=1` and
`go test -race ./...` pass; `golangci-lint run` reports zero issues.

## Limits

This is a refusal to falsify provenance, not proof of installed bytes. It does
not notice recipes that never pinned a checksum, does not hash extracted
payloads, does not cover PATH-only archive installs that bypass the tracked
archive marker, and does not reconcile the status view (`status` can still show
the package as present) or the cross-process TOCTOU window. Full installed-file
identity and cross-root ownership remain open under `dep-fv6` and ADR-010.
