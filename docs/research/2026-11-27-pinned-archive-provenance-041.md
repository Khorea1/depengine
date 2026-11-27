# Delivery 041 — A pinned archive can no longer be inferred from presence

**Date:** 2026-11-27 (America/Recife).
**Scope:** executor, HTTP/GitHub compatibility and observation. No schema,
state-version or adapter-interface change.

## Problem

028 refused to relabel a satisfied archive when both the tracked record and the
selected candidate carried literal, different checksums. Three holes remained:

1. A tracked, depengine-owned archive whose recorded checksum was missing or
   unresolved (`sha256:auto`) was treated as incomparable, so presence alone
   allowed the record to be rewritten as a newly pinned artifact.
2. A pinned archive with `entrypoints` but no managed archive ownership — for
   example a payload the operator installed by hand — was adopted as satisfied
   and recorded with a checksum depengine never verified.
3. A pinned archive declaring only `binary`/`extract_to` had no way to tie the
   observed file to the archive at all, yet `install` accepted it, downloaded,
   and recorded the checksum; observation then reported that file as present.

In every hole the archive checksum authenticates downloaded bytes, not the
extracted payload, so presence cannot prove which artifact produced it.

## Change

- `trackedArtifactConflictMessage` now compares the selected literal checksum
  against the tracked record even when the recorded checksum is empty or
  `*:auto`, and refuses with a diagnostic that does not invent an installed
  checksum. Unpinned candidates and equal concrete pins keep their behavior
  (`already installed`, no mutation).
- A candidate with declared `entrypoints` (typed or untyped) whose target is
  not managed, depengine-owned archive state is refused before mutation. An
  external payload cannot be matched to the selected checksum.
- `checkDownloadHostCompatibility` rejects a pinned archive that declares no
  entrypoints. The failure is terminal, so a later candidate cannot hide a
  broken declaration behind fallback.
- Observation for a pinned archive without entrypoints is `unknown` rather than
  `present`; an unpinned archive keeps presence-only observation.
- `why` applies the same provenance guard and reports
  `artifact_provenance_conflict`; later candidates are reported blocked exactly
  as during install. Lock resolution classifies terminal declaration defects as
  `invalid_declaration` instead of `host_incompatible`.

## Evidence

Hermetic, against the real executor and CLI:

- `TestPinnedArchiveWithoutEntrypointsRefusedBeforeDownload` (app): install
  exits non-zero, the HTTP server receives no request, and no tool is tracked.
- `TestPinnedArchiveNeedsEntrypointsBeforeMutation` covers both HTTP and GitHub
  adapters for missing, untyped, typed, unpinned and unresolved-checksum
  declarations.
- `TestSatisfiedArchiveWithoutKnownChecksumCannotBeRelabeled` covers empty and
  `sha256:auto` recorded checksums: the install fails naming the selected
  artifact and the recorded checksum is unchanged.
- `TestSatisfiedArchiveCannotBeRelabeledAsAnotherArtifact` and
  `TestWhyExplainsArchiveProvenanceConflict` cover differing, missing,
  unresolved and equal checksums through install and `why`.
- `TestExternalPinnedArchiveIsNotAdopted` covers an entrypointed external
  payload both untracked and `observed_only`, and asserts install and `why`
  refuse without rewriting state.
- `TestFrozenArchiveFromAnotherSchemaCannotRelabelTrackedState` drives two
  independent project schemas through the real CLI with `--frozen-lockfile`:
  the second schema's different pinned archive is refused before any download,
  and the tracked checksum and installed bytes stay those of the first
  schema.
- `TestHTTPObservePinnedArchiveWithoutEntrypointsIsUnknown` covers destination
  and PATH presence, and the unpinned control.

`go build ./...` and `go test ./internal/httpdownload ./internal/exec
./internal/app -count=1` pass.

## Limits

This is provenance refusal, not installed-byte identity: extracted payloads are
still not hashed, unpinned recipes remain presence-only, and the guard does not
cover cross-root ownership or the documented decision that a pinned archive
must declare entrypoints. An operator with an external payload must inspect and
remove it before reinstalling, and `forget` an `observed_only` record first.
