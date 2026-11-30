# Security

depengine can verify some facts about an install. It cannot prove that software
from a trusted-looking source is safe.

## Arbitrary code

Hooks and build commands execute arbitrary code. String commands use a shell;
`run = ["program", "arg"]` keeps argument boundaries explicit, but the program
still has the permissions of the depengine process.

Execution paths marked as arbitrary code require the explicit permission gate.
depengine stops before running them unless you pass `--allow-arbitrary-code`.

`--dry-run` does not run install adapters or hooks and does not write state,
lockfiles, package-source changes, or cache entries. Planning may still perform
read-only checks and network resolution.

## Sources are not trust

Fields such as `source`, `registry`, `remote`, `bucket`, `channel`, revision,
and digest tell depengine what to request. They do not make that source safe.
Package-manager signing and trust policies still belong to the underlying
ecosystem.

Prefer immutable identities when available: checksums, container digests, and
Git commits are easier to replay and audit than branches, tags, channels, or
mutable URLs.

## Self-update

`depengine self update` clones and builds the repository named by its recipe,
so it compiles code from that source and must be treated as executing it. The
embedded recipe is the default; `--recipe <path>` substitutes another
project-schema fragment and is exactly as trusted as that file. Use the default
HTTPS upstream or a repository you trust, and pin `--ref` to a tag or commit
when reproducibility matters. The command verifies that the new binary answers
`version` and swaps it atomically, but it does not verify a signature, SBOM, or
publisher identity. A local path or `file://` source is accepted for development
and is exactly as trusted as that directory.

## Catalog imports

A catalog recipe is declarative, not automatically safe. `depengine import`
rejects lifecycle hooks, command-typed fields and plans that require arbitrary
code (using the same predicate as the execution gate). It also rejects
`secret_ref`, `checksum_secret_ref`, `signature_secret_ref` and credential
references on declared package sources. Shared recipes cannot select an
operator's environment credentials or silently forward them to a publisher.
Declare any credentials needed for private installations in the **local**
project schema or personal manifest, not in a shared catalog recipe.

Import requires a `checksum` for every candidate that downloads an artifact,
and warns when `checksum = "<algo>:auto"` makes verification trust-on-first-use
(TOFU). A `checksum_secret_ref` cannot satisfy this requirement in a catalog
recipe because credential references themselves are forbidden.

The same rule applies when a recipe is read from the catalog, so placing a file
in a catalog root manually cannot bypass import. For candidates with
`distributions`, every declared variant must inherit or declare a checksum;
a checksum on one sibling does not cover another. Lookup fails closed before
the recipe is merged or executed.

Import does not verify where a recipe or its artifacts come from: depengine does
not sign or allowlist recipe sources. The preview lists the *declared* source
selectors, package sources, artifact origins, checksum/signature sidecars and
per-distribution sidecar overrides. It cannot predict runtime redirects,
package-manager defaults or external manager network requests. Preview URL
origins are sanitized to a scheme and host, not the full requested path.

For a recipe received from outside the machine, obtain its canonical digest
from an **independently trusted** channel, then use
`depengine import ./tool.toml --expected-digest sha256:<64 lowercase hex>`.
An absent or mismatched pin is rejected before the recipe is written. The pin
protects the contents accepted at import against unexpected modification; it
does **not** prove publisher identity, guarantee artifact safety, or establish
trust in the channel that supplied the digest. Without the flag, import remains
explicitly unverified (for backward compatibility). The recipe is written
atomically as authored, and the canonical digest is also what v2 locks pin.

## Checksums and signatures

Artifact checksums are verified before installation when declared. Signature
verification is only available on methods that model it explicitly.

A signature is only useful if you trust the signing key. Supplying a key to
depengine does not establish that trust by itself.

MD5 and SHA-1 checksums remain supported for explicit compatibility with
upstream checksum files. They do not resist deliberate collision attacks;
use SHA-256 or SHA-512 for new checksum declarations. Legacy checksums are
not signatures or proof of publisher identity.

HTTP(S) artifact and signing-key URLs reject embedded credentials.

## Release artifacts

Project releases publish several verification inputs:

- SHA-256 checksums for release archives;
- keyless cosign signatures and certificates for the checksum file;
- GitHub build provenance for the checksum file;
- SPDX SBOMs for release archives.

For stronger release verification, check the archive checksum, verify the
cosign signature against this repository's release workflow identity, and
verify the GitHub provenance against `Khorea1/depengine`.

```sh
cosign verify-blob \
  --certificate <checksums>.pem \
  --signature <checksums>.sig \
  --certificate-identity-regexp '^https://github.com/Khorea1/depengine/\.github/workflows/release\.yml@refs/tags/v.+$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  <checksums>

gh attestation verify <checksums> --repo Khorea1/depengine
```

## Credentials

Do not put credentials in schema or manifest URLs. Use the authentication
mechanism provided by the package manager or service. A `github` method may
declare an env-backed `secret_ref`; the reference participates in static
planning while execution reports and persisted state omit it. The value is
resolved only in process for release resolution and asset download. When no
typed reference is declared, GitHub release access can still use
`GITHUB_TOKEN`, `GH_TOKEN`, or existing `gh` authentication.

For env-backed typed references, depengine reads the value in its own process
and removes the referenced variable from child process environments during
the affected tool's probes, hooks, preparation, and install. This applies to
normal runs and direct resolved-candidate upgrades. Other environment
variables keep their usual behavior. Custom runners that launch processes
must honor the same context-scoped exclusion.

For `remove`, supply `--schema` to exclude typed reference variables declared
in that schema while verifying, removing, and cleaning up a tool. Removal
without a schema relies on persisted state, which intentionally does not
retain secret reference names and therefore cannot identify those variables
for exclusion. References declared only in a personal manifest are likewise
unavailable to removal.

Typed `http`, `appimage`, `android`, `msi`, `exe`, `msix`, `appx`, `macpkg`,
and `dmg` methods can reference
env-backed credentials with `secret_ref`, `checksum_secret_ref`, and
`signature_secret_ref`. Typed `github` methods can use `secret_ref` for
release API resolution and GitHub asset transport. Secret values are not placed
in command argv, plans, lockfiles, state, reports, diagnostics, or logs.
Authenticated HTTP requests use the Go backend even when curl or wget is
available.

Bearer credentials are never sent over remote plaintext HTTP. Explicit
authenticated artifact, checksum, and signature URLs must use HTTPS; the same
rule is rechecked after runtime URL resolution before the Authorization header
is attached. Authenticated redirects to remote plaintext HTTP are rejected
rather than followed without the header; HTTPS cross-origin redirects may
continue only after Authorization is removed. Plain HTTP is accepted only for
the local loopback interface (`localhost`, `127.0.0.0/8`, or `::1`) so
local registries and test fixtures do not require certificates. Public,
unauthenticated downloads retain their existing HTTP/HTTPS behavior.

For `appimage`, `android`, and `msi` candidates declared with `repo` +
`asset`, wrapper secret references authenticate the resolved artifact and
explicit checksum/signature sidecar requests only. They do not authenticate
GitHub release API discovery. Use a typed `github.secret_ref` when private
GitHub API resolution is required.

Typed `git` methods can use `secret_ref` only with a credential-free HTTPS
repository URL. The Bearer token is passed through a per-child environment
override and Git URL-scoped configuration for clone, revision fetch, and
recursive submodule operations. Build commands receive no token, and depengine
does not persist it. Redirects are disabled on the credential-scoped origin to
prevent cross-origin forwarding. Without `secret_ref`, Git retains its existing
credential-helper behavior; an explicit reference never falls back when
resolution fails.

Git-backed Cargo methods can also use `secret_ref` with a credential-free HTTPS
`git` URL. depengine performs the authenticated clone and revision fetch first,
then invokes `cargo install --path` on the temporary local checkout without the
token-bearing Git environment. This keeps the credential out of Cargo itself,
including crate build scripts and procedural macros. An explicit reference
fails closed when it cannot be resolved.

Typed `container` methods pair `auth_username` with an env-backed `secret_ref`
for registry access. Mutable tags are resolved to OCI manifest digests before
execution; authentication follows the registry challenge, does not send Basic
credentials preemptively to the manifest endpoint, refuses bearer-token
exchange over plaintext HTTP except on loopback, and strips Authorization on
cross-host redirects. The resulting tag/digest pair may be written to the lock,
but the credential is not. For the Docker or Podman pull itself, depengine
writes a private temporary auth file with one registry entry, passes its
location to that child process, and removes the file when the pull returns. The
secret is absent from argv and the child environment; output from the
credentialed pull is suppressed. Docker's temporary client configuration is
isolated from the user's normal client configuration for that pull.
Authenticated Podman pulls require an explicit registry in `source` so the auth
entry matches the pull target.

Bearer credentials are retained across same-origin redirects and removed before
following a cross-origin redirect. The primary artifact credential is never
implicitly reused for checksum or signature sidecars. A checksum credential is
sent only to an explicitly configured `checksum_url`; inferred checksum URLs
remain anonymous. A signature credential is sent only to `signature_url`.

depengine redacts common token/password flags, Authorization/Cookie headers,
and URL userinfo from subprocess output where possible. State persistence also
rejects values that look like secrets. Redaction is a fallback, not a safe way
to store credentials in configuration.

## Privilege escalation

Some package managers and installer formats need elevated privileges. Keep the
privileged operation as narrow as the adapter allows. Running an installer as
root or Administrator does not make the installer trustworthy.

Opaque vendor installers and arbitrary scripts provide less inspectable
ownership and rollback behavior than package managers or verified archives.

## Package sources and keys

Adding a repository, tap, bucket, or signing key changes host configuration
beyond one package. depengine tracks these changes per candidate where the
adapter supports it and avoids deleting shared resources without ownership
evidence.

For a Brew tap or Scoop bucket declared with an explicit URL, a pre-existing
same-name source is accepted only when its configured Git origin matches that
URL. Source URLs are required to be credential-free and cannot contain query
strings or fragments; authenticated source setup uses the typed `secret_ref`
transport instead. Transaction recovery retains that credential-free URL so an
interrupted add/remove is not reconciled using weaker name-only evidence.

Lockfiles hash candidate host-source `kind`/`name`/`url` declarations and
frozen installs reject missing or changed source identity. This protects
the project's requested source configuration from silent drift; it does not
pin mutable repository contents or prove publisher trust.

Source ownership is reference-counted per tool. A successful candidate claim
stores the tool as a dependent of every source it uses, atomically with the
tool state through the candidate WAL. Removal, undo and forget release that
claim; a source is removed only when the last depengine dependent is released,
its host presence is still proven (including the configured Git origin for
Brew taps and Scoop buckets), and the ownership record says depengine created
it. Undo and forget keep the zero-ref record because they do not verify host
cleanup; a source observed as pre-existing stays `external` with zero
dependents and is never removed by depengine. Failed cleanup keeps the
zero-ref owned record so the next removal can retry. Removal does not
automatically uninstall prerequisites: inspect them and explicitly remove any
that are no longer needed. A zero-ref prerequisite record whose tool is no
longer tracked, and a dangling dependent claim left in older state, can be
cleared with `depengine forget <tool>` once no tracked tool requires it.

## Lockfile

`depengine.lock` improves reproducibility; it is not a trust root. Review lock
changes like source changes and protect the repository that stores them.

`depengine install` never writes `depengine.lock`. In particular, a
successful frozen install consumes the file it validated and leaves it
byte-for-byte unchanged. Unlocked policy installs do not create shared pins.
Frozen validation runs before execution and fails closed when
a required pin or a stored method identity is missing or no longer matches, so
nothing is re-resolved or dropped to fill a gap. It cannot tell you whether an
upstream registry, package, signing key, or mutable reference is trustworthy.

Lock coverage is not universal yet. See
[support boundaries](support-boundary.md) for the current limits.

## Reporting vulnerabilities

Do not include tokens, private manifests, or other credentials in public bug
reports. Follow the repository's `SECURITY.md` instructions when available.
