# Version sources and structured publisher checksums (2026-11-22)

## Problem and decision

An immutable SHA-256 recorded in a public recipe goes stale when publishers
release new builds. Removing the checksum is unsafe; treating `latest` as an
identity is unreproducible. Go's `https://go.dev/dl/?mode=json&include=all`
provides release-level stability metadata and file-specific SHA-256 digests.

Introduce two **separate** capabilities without making catalogs executable:

1. `checksum_file_format = "json"` for HTTP sidecars containing objects with
   exact `filename` and algorithm-named digest keys (e.g. `sha256`). Traverse
   nested JSON arrays/objects; require **exactly one** matching filename and a
   correctly sized digest. No cross-file, prefix, basename-substring or
   first-match fallback. Arbitrary JSON schemas are not inferred.
2. `http.version_source = "go-json"` as a **named, provider-specific** release
   selector. The publisher index determines stable versions and the SHA-256 of
   the exact release filename. Valid selectors: `latest`, `major.minor` (newest
   stable patch on that line), or `major.minor.patch` (exact stable release).
   Missing versions, missing/duplicate files or malformed hashes block install.

The `golang` official recipe selects the latest stable release by default for
its **Linux amd64 HTTP candidate**; native/AUR methods retain their declared
precedence. A project can use `method_only = ["http"]` and override the HTTP
candidate's `version` when it deliberately wants an upstream tarball.

## Reproducibility and trust boundary

- The resolver fetches publisher metadata **before** mutation, chooses one
  concrete URL, canonical version and literal `sha256:<64 hex>`, then projects
  those into lock v2. The requested selector remains separately recorded.
- Frozen installation uses that persisted URL and checksum, and **never**
  re-queries moving release metadata. This is essential for old locked builds
  to remain reproducible even after newer releases appear.
- Failure to fetch or validate metadata means **Unknown/failed resolution**,
  never package absence and never an unchecked fallback download.
- The checksum source is still trust-on-first-use unless independently signed
  or pinned. The public recipe's declared HTTPS publisher origin is a trust
  input, not a cryptographic signature. Do not describe JSON as inherently
  authenticated or as support for arbitrary signed metadata formats.
- Shared recipes normally require literal artifact SHA-256. The curated
  `golang` HTTP candidate is a narrow exception because it resolves an exact
  publisher hash **before** installation and immutable lock projection.

## Scope left open

This change does **not** provide universal version resolution for every
manager/repository or arbitrary JSONPath/JQ extraction. A future generic
provider contract should explicitly model source ownership, version vocabulary
(exact/range/stable/latest/channel), prerelease policy, platform asset matching,
checksum and signature provenance, pagination, timeouts/caches, ambiguity
handling, immutable lock projection, and refresh/update semantics. Adapter
support and end-to-end lock tests must precede exposure in shared recipes.

The existing Go package manager and native adapters retain their own native
version semantics; do not pretend that a static HTTP version applies to them.

## Test boundary

The suite exercises nested JSON success/failure, ambiguous files and releases,
latest/minor/exact release selection, index mutation after lock projection,
checksum mismatch, strict config validation, schema generation, curated catalog
import, and full offline Go test/build/vet. It does **not** install the Go
archive on a real user machine or verify all upstream platform permutations.
