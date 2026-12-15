# `schema.toml` reference

This is the full reference for `schema.toml`. For setup and common commands,
start with the [README](../README.md#quick-start).

depengine currently accepts `schema_version = 1` only. The format is still
pre-freeze, so version 1 is not yet a permanent backward-compatibility promise.
See [file format compatibility](compatibility.md).

A schema declares **tools** and one or more **install methods** for each tool.
depengine tries candidates in configured priority order until one succeeds.
TOML declaration order does not choose that priority.

### Explicit candidates and closed order

The opt-in `candidates` and `candidate_order` fields use the same syntax in
project `[tools.NAME]`, manifest `[packages.NAME]`, and catalog recipes:

```toml
[tools.example]
candidates = [
  { kind = "go", label = "primary", config = { pkg = "example.org/tool" } },
  { kind = "native", config = { pkg = "tool" } },
]
candidate_order = [
  { kind = "go", label = "primary" },
  { kind = "native" },
]
```

Each entry is a complete method table with a `kind`, optional `label`, and
`config`; no native fallback is inferred. The identity is the pair of kind and
label. A candidate declared through `candidates` replaces the entire lower
candidate with that identity; an upper legacy declaration retains legacy
field-merge behavior. Other identities remain available, so `candidates = []`
does not remove lower candidates. An explicit `candidate_order` is an
exhaustive literal sequence, not a kind selector: an empty list selects no
candidates. It replaces a lower layer's order. Do not combine `candidates`
with legacy method declarations in one tool table, or `candidate_order` with
`method_prefer` or `method_only`. Legacy declarations without these fields
retain their existing v1 behavior.

`depengine migrate-preview --file FILE --kind project --isolated` prints a
read-only migration for an isolated project, personal manifest (`--kind
manifest`), or catalog recipe (`--kind recipe`). It translates supported
legacy methods and preserves tool metadata, defaults and candidate
configuration. When shorthand creates an inferred native fallback, the
shorthand remains in place and the preview adds a closed order instead of
falsifying the fallback's identity. The preview compares candidates and their
order for native managers and refuses cases it cannot establish as equivalent.
For a manifest used with a project, use `--kind manifest --project PROJECT`
with `--no-catalog` or explicit `--catalog ROOT` flags instead of `--isolated`.
Explicit catalog roots also include builtin recipes. The project may declare
methods and policy: the preview accepts them only when resolution preserves
the effective candidates, ordering, defaults, warnings and existing field and
candidate provenance in the supplied project, for the resolved tools and
default optional selection. It does not compare other projects, manifest or
catalog tools filtered out of that resolution, or alternate optional selections.
The new candidate order has its own provenance entry. Catalog recipes that
would be replaced or whose fallback would be excluded are refused.
`--isolated` confirms that no other layer contributes; it does not establish
safety in a layered project. Review the output and effective-diff notice.
Leading document comments are preserved. For named tool tables without an
existing method or candidate policy, internal comments are preserved byte for
byte by retaining the legacy methods and inserting only `candidate_order`.
Other internal-comment layouts are refused rather than moved. Preview output
may contain credentials; the closed order excludes future lower-layer candidates.
No files, state or locks are changed; a changed definition or catalog digest
may require a deliberate lock update.

Unless a section says "complete", examples below are fragments. Bare tool
assignments belong under `[tools]`; `[tools.NAME...]` examples assume the file
already contains `schema_version = 1`. See
[`schema.example.toml`](../schema.example.toml) for a larger complete example.

**On this page:**

- [Naming a tool](#naming-a-tool): simple names, per-manager names, ecosystem buckets
- [Custom sources](#custom-sources): git forks, manual builds, HTTP artifacts
- [Method reference](#method-reference): one-line syntax for every method
- [Hooks & dependencies](#hooks--dependencies): hooks before installation, tool-to-tool `requires`
- [Platform targeting](#platform-targeting): `when` conditions, multi-method fallback
- [Method control](#per-tool-method-control): `method_prefer`, `method_only`, tool-wide `version`
- [Placeholders](#placeholders): `{arch}`, `{os}`, `{latest}`, and more
- [Manifest merge rules](#manifest-merge-rules): how schema + personal manifest combine

---

## Complete copy-paste documents

These examples are complete files and are validated by the test suite.

### Minimal project schema (complete)

```toml
schema_version = 1

[tools]
simple = ["zsh", "bat"]
```

### GitHub release schema (complete)

```toml
schema_version = 1

[tools]
yq = { method_only = ["github"], github = { repo = "mikefarah/yq", asset = "yq_{os_any}_{arch_any}" } }
```

### Ordered candidates and hooks (complete)

```toml
schema_version = 1

[defaults]
method_order = ["native", "cargo", "github", "http"]

[tools]
myapp = { method_prefer = ["cargo"], pre_install = { run = ["test", "-x", "/usr/bin/cargo"] }, post_install = { run = ["myapp", "--version"] }, cargo = true }
```

### Personal manifest admitting new tools (complete)

```toml
schema_version = 1

[manifest]
allow_new_tools = true

[packages]
personal-tool = { git = { url = "https://github.com/example/personal-tool", depth = 1 } }
```

---

## Naming a tool

`depengine add ripgrep` adds `[tools.ripgrep]` to an existing schema without
installing anything or selecting a method. A catalog recipe or personal manifest
can supply its methods. Without one, the identity alone is inert: declare a
method explicitly, such as `native = "ripgrep"`, or supply a recipe. Run
`depengine why ripgrep --fields` with the same schema and catalog options to
inspect the effective candidates and their origins before installation.
`depengine add ripgrep --dry-run` prints the resulting schema without writing it.

Project fields take precedence over personal manifest fields, which take
precedence over catalog recipe fields. An empty identity does not override
methods supplied by a lower layer. This differs from `simple` below, which
declares a native method.

An Aqua registry entry is not a depengine recipe. `add` does not extract Aqua
metadata or generate one; using a delegate that supports Aqua is distinct from
translating the registry's platform, version and integrity rules.

### Simple tool (name = package everywhere)

```toml
simple = ["zsh", "bat", "kitty", "mpv"]
```

### Description (optional metadata)

```toml
[tools.ctpv]
description = "File previews for the lf file manager"
requires = ["file", "chafa"]
```

`description` is a literal string without control characters, accepted in
project tools, manifest packages and catalog recipes. It follows normal layer
precedence: project > personal manifest > catalog. Omission inherits the lower
layer; `description = ""` clears it. It does not select a method or change the
installed-state fingerprint. `why <tool>` (including JSON) and `catalog list`
show descriptions. Catalog recipe digests still cover the entire canonical
recipe, including this metadata, so a frozen catalog lock may need an update
after a recipe description changes. Descriptions are not interpolated.

### Package name varies per native manager

```toml
fd   = { apt = "fd-find" }                 # "fd" on all others
nvim = { pacman = "neovim", apt = "neovim" }
```

Native manager aliases are explicit candidates, not operating-system clans. Only uniquely identifying or explicitly disambiguated manager names are global method aliases. The shared `pkg` executable is not a global alias; `pkg_overrides = { pkg = "..." }` remains valid inside `native` for clans such as Termux and FreeBSD. On macOS, `brew` remains the default `native` provider; selecting MacPorts uses an explicit `port` method, for example `delta = { port = "git-delta", method_prefer = ["port"] }`. Use `method_only = ["port"]` for MacPorts without a Homebrew fallback, or `method_only = ["native"]` for the platform default. MacPorts does not change the host `macos` clan.

### Language ecosystem managers

```toml
organize = { pip = "organize-tool", pipx = "organize-tool" }
fzf      = { go  = "github.com/junegunn/fzf" }
lf       = { go  = "github.com/gokcehan/lf" }
```

### `true` shorthand and ecosystem buckets

When the package name equals the tool name, use `true` instead of repeating it.
Buckets expand to every method in an ecosystem at once.

| Bucket | Expansion |
|--------|-----------|
| `python = true` | `{ pip = true, pipx = true, uv = true }` |
| `node = true` | `{ npm = true, pnpm = true, bun = true }` |

```toml
ruff     = { python = true }   # ≡ { pip = "ruff", pipx = "ruff", uv = "ruff" }
prettier = { node = true }     # ≡ { npm = "prettier", pnpm = "prettier", bun = "prettier" }
```

> Explicit methods are **not** overridden by the bucket:
> `organize = { pip = "organize-tool", python = true }` keeps `pip` as
> `"organize-tool"` and only expands `pipx`/`uv`.
>
> Buckets also accept a package name string or a config map:
>
> ```toml
> organize = { python = "organize-tool" }
> # ≡ { pip = "organize-tool", pipx = "organize-tool", uv = "organize-tool" }
> ```
>
> `python = false` does not expand: the engine treats `python` as an
> unknown method and errors on `validate`. `all = true` does not exist:
> too imprecise, risks installing the wrong package from the wrong
> ecosystem.

---

## Custom sources

Generic `http` and `github` methods reject `.deb` artifacts because they do not
own dpkg package identity, observation, or removal. Use the dedicated `deb`
method below for Debian package lifecycles.

### Cargo with a custom git source

For forks or sources outside the official registry:

```toml
matugen = { cargo = { git = "https://github.com/InioX/matugen", rev = "0123456789abcdef" } }
```

Cargo Git installs accept exactly one of `branch`, `tag`, or `rev`; each of
those fields requires `git`. Registry installs can select a registry and exact
crate version:

```toml
ripgrep = { cargo = { pkg = "ripgrep", registry = "corp", version = "14.1.1" } }
```

`cargo.git` is mutually exclusive with `cargo.version` and `cargo.registry`.

Private HTTPS Cargo Git sources may declare
`secret_ref = { provider = "env", name = "PRIVATE_CARGO_TOKEN" }`. The URL
must be credential-free HTTPS. depengine uses the resolved value only for an
origin-scoped authenticated Git clone/fetch into a temporary checkout, then
runs `cargo install --path` against that checkout without the credential in
Cargo's environment or argv. An explicit missing or invalid reference fails
the candidate instead of falling back to ambient credentials.

Cargo also accepts typed build/profile options: `features = ["..."]`,
`no_default_features = true`, `bins = ["..."]`, `target = "<triple>"`, and
`root = "<path>"`. `root` is used consistently by install, check, and remove;
selected bins are verified from `cargo install --list`.

For Go tools, `version` selects the suffix passed to `go install` instead of
the default `@latest`:

```toml
stringer = { go = { pkg = "golang.org/x/tools/cmd/stringer", version = "v0.36.0" } }
```

### Git: clone + manual build

```toml
ctpv = { git = { url = "https://github.com/NikitaIvanovV/ctpv", build = [{ run = ["make"] }, { run = ["sudo", "make", "install"] }] } }
```

| Field | Required | Description |
|-------|----------|--------------|
| `url` | yes | Git repository URL |
| `secret_ref` | no | Env-backed Bearer credential reference for a credential-free HTTPS URL; scoped to that HTTPS origin for clone, fetch, and recursive submodules. Missing or invalid secrets fail the candidate. |
| `build` | no | Command `{ run = ["program", "arg", ...] }`, or a list of commands, run in the cloned directory. Legacy strings remain POSIX `sh -c` shorthand. |
| `branch` | no | Branch to clone; mutually exclusive with `tag` and `rev` |
| `tag` | no | Tag to clone; mutually exclusive with `branch` and `rev` |
| `rev` | no | Exact Git revision/commit to fetch and check out detached |
| `depth` | no | Non-negative clone/fetch depth as an integer or numeric string: `1` is the default; `0` requests full history |
| `submodules` | no | Run `git submodule update --init --recursive` after the selected revision is checked out |
| `extract_to` | no | Directory to copy build artifacts into |
| `artifact` | no | File or directory inside the clone to copy to `extract_to`; defaults to the clone root |
| `binary` | no | Binary name for check/remove; required for removal from shared directories |
| `managed_paths` | no | Absolute paths owned by the recipe; all must exist for `Check`, and removal deletes only these exact targets |

Revision-aware verification is available when `extract_to` retains the clone root (the default or root artifact) and `managed_paths` is not active: depengine observes the checkout's actual HEAD commit. If that declared checkout exists but its Git metadata or HEAD cannot be verified, observation is broken rather than silently treated as absence. For a single installed binary with `extract_to` and `binary`, **clean Go builds** with embedded `vcs.revision` and `vcs.modified=false` also expose the installed commit, even after the temporary clone is removed. Set `-buildvcs=true` in `go build` to require VCS stamping. Unstamped, modified or non-Go binaries retain presence-only semantics. The revision is not a signature or proof of the remote publisher's identity; other non-root and managed-path artifacts remain presence-only.

On upgrade, a Git method detaches its tracked target to a sibling
`<target>.depengine-old` path before building the replacement. A failed build,
install, or verification restores the old target; a successful replacement
removes the backup after the new state is durable. `managed_paths` entries are
detached individually. Windows keeps the ordinary remove-then-install path
because a running executable cannot be renamed there. Single-file Git artifacts
are staged and renamed atomically instead of deleting the destination first.

For example, set `secret_ref = { provider = "env", name = "PRIVATE_GIT_TOKEN" }`
on a Git method that clones a private HTTPS repository. depengine passes the
token only through the Git child process environment. It is absent from argv,
logs, plans, lockfiles, reports, and state. Redirects are disabled for that
credential-scoped origin to prevent forwarding the token to another origin.
Typed Git authentication cannot be combined with a `{latest}` URL because that
placeholder is resolved before execution without access to the runtime secret.
Without `secret_ref`, Git keeps its existing credential-helper and ambient
credential behavior.

### Debian packages: install and track a `.deb`

Use the dedicated `deb` method so depengine can inspect package metadata,
verify configured identity, and persist the exact package/version/architecture
for observation and removal:

```toml
fastfetch = { deb = {
  url = "https://github.com/fastfetch-cli/fastfetch/releases/download/{latest}/fastfetch-linux-amd64.deb",
  pkg = "fastfetch",
  architecture = "amd64",
  checksum = "sha256:auto",
  when = { distro_family = ["debian", "mint"], arch = ["x86_64"] }
} }
```

`pkg`, `version`, and `architecture` are optional expected values; when supplied,
each must match package metadata before dpkg is invoked. Metadata is recorded
after installation and used to refuse removal if the installed identity has
changed. The adapter requires `dpkg`, `dpkg-deb`, and `dpkg-query`.

`.deb` is a distribution-specific package format, not a portable Linux
binary. The `deb` method accepts a generic `.deb` automatically on Debian-family
targets (including the separate `mint` clan). On native Termux, a `.deb` built
specifically for Termux must be scoped explicitly with
`when = { distro_family = ["termux"] }` or `distro_id = ["termux"]` so a
Debian/Ubuntu package is not mistaken for a Termux package merely because both
environments provide `apt`/`dpkg`. A `proot-distro` Debian/Ubuntu guest is
detected as that guest distro and follows the normal Debian-family rule. Other
non-Debian targets reject `.deb` by default; an exact
`distro_family`/`distro_id` condition acts as an explicit author override for a
package known to be built for that target. CPU architecture remains a separate
compatibility requirement; hard-coded `amd64`/`arm64` artifacts should also be
gated with `when.arch` (or expressed through the appropriate architecture
mapping/placeholders).

### HTTP: download and extract an artifact (archive or binary)

```toml
fastfetch = { http = {
  url = "https://github.com/fastfetch-cli/fastfetch/releases/download/{latest}/fastfetch-linux-amd64.tar.gz",
  checksum = "sha256:auto",
  when = { distro_family = ["debian", "mint"], arch = ["x86_64"] }
} }
```

For HTTP requests that require Bearer authentication, add typed references to
environment variables for the exact request purpose:

```toml
[tools.private-tool.http]
url = "https://downloads.example.com/private-tool.tar.gz"
secret_ref = { provider = "env", name = "PRIVATE_TOOL_TOKEN" }
checksum = "sha256:auto"
checksum_url = "https://downloads.example.com/private-tool.tar.gz.sha256"
checksum_secret_ref = { provider = "env", name = "PRIVATE_TOOL_CHECKSUM_TOKEN" }
signature_url = "https://downloads.example.com/private-tool.tar.gz.sha256.sig"
signature_secret_ref = { provider = "env", name = "PRIVATE_TOOL_SIGNATURE_TOKEN" }
signing_key = "release-key-2026"
```

`secret_ref`, `checksum_secret_ref`, and `signature_secret_ref` each contain
exactly `provider` and `name`. The supported provider is `env`; `name` is the
environment variable name, not the token itself. depengine resolves references
only when this HTTP candidate reaches real execution. Missing, empty, invalid,
or unsupported references fail this candidate so another configured method can
be tried. Values remain in process memory and authenticated requests use the
in-process Go HTTP backend.

Credentials are request-specific. `secret_ref` authenticates only the primary
artifact request, `checksum_secret_ref` only an explicitly configured
`checksum_url`, and `signature_secret_ref` only `signature_url`. depengine never
implicitly forwards the primary artifact credential to checksum/signature
sidecars or to an automatically inferred checksum URL.

Any URL that receives one of these Bearer credentials must use HTTPS. depengine
rejects explicit remote `http://` URLs during validation and rechecks the
resolved URL immediately before attaching the Authorization header, so a
`repo` + `asset` resolution cannot bypass the rule. The only plaintext
exception is the local loopback interface (`localhost`, `127.0.0.0/8`, or
`::1`). Unauthenticated HTTP downloads are unaffected.

The same three typed Bearer references are available on `appimage`, `android`,
and `msi`, because those methods delegate artifact transfer to the HTTP
transport. With a direct `url`, `secret_ref` authenticates that artifact
request. With `repo` + `asset`, depengine still performs release discovery
through the existing public GitHub resolution path; the wrapper `secret_ref`
is applied only after the asset URL has been resolved. Use the `github` method
when authenticated GitHub release API resolution is required.

> `checksum` accepts a literal hash (`sha256:...`) or `:auto` (automatic
> resolution). `:auto` verifies artifact integrity against the fetched checksum,
> but an unsigned checksum sidecar is Trust On First Use and does not authenticate
> the hash source.
> Without `checksum_url`, depengine may infer a sidecar from the artifact URL;
> that same-host hash has the same limitation. A valid detached GPG signature
> checked with the configured `signing_key` authenticates the checksum file to
> that trusted key. A literal checksum avoids mutable sidecar lookup. Use
> `sudo_required = false` if root isn't needed.
>
> **If `checksum` is omitted entirely, the file is installed with no
> integrity check at all.** Treat that the same as any other
> arbitrary-code-execution risk in the schema.
>
For a JSON checksum source (`checksum_file_format = "json"`), depengine traverses
nested JSON objects/arrays, matching a **unique** object with `filename` equal
to the downloaded artifact's exact filename and a field matching the declared
hash algorithm (for example `sha256`). Missing, duplicated, malformed or
incorrect-length hashes fail closed. JSON checksum metadata is not itself a
signature; when obtained over HTTPS, integrity is anchored in the publisher
endpoint and its TLS trust unless a detached signature is configured.

For example, the curated `golang` recipe uses publisher metadata, so users
can select a version without editing download URLs or checksums:

```toml
schema_version = 1
[tools.golang]
method_only = ["http"]  # choose the version-aware archive rather than native packages
[tools.golang.http-linux-x64]
kind = "http"
version = "1.27"  # latest stable patch in 1.27; also accepts "latest" or "1.27.4"
```

Version resolution reads the configured official-style Go JSON index, selects
only stable releases, matches the versioned artifact filename, and captures the
exact SHA-256 into the resolved plan. The v2 lock stores that concrete URL,
version and hash; frozen installation uses the stored plan rather than
re-querying the moving index. Other publishers can already use JSON checksum
metadata with `filename` and algorithm-named digest fields, but a generic
version-index vocabulary is not yet implemented. A checksum discovered at
resolution remains dependent on the source's trustworthiness (HTTPS/TOFU),
not a publisher signature or independently authenticated digest. Go's version source is an
explicit provider; it must not be silently applied to other tools.

For Debian package compatibility and target rules, see the dedicated [`deb` method](#debian-packages-install-and-track-a-deb). Generic HTTP downloads do not install or remove `.deb` packages.

| Field | Required | Description |
|-------|----------|--------------|
| `url` or `repo` + `asset` | yes | Exactly one artifact source. Literal URLs support runtime URL placeholders such as `{latest}`, `{arch}`, and `{os}`. `repo` + `asset` uses GitHub release asset matching. |
| `release` | no | Named GitHub release tag for `repo` + `asset` |
| `branch` | no | GitHub release tag expressing rolling-branch intent; when set, it takes precedence over `release` |
| `checksum` | no | `"sha256:<hex>"`, `"md5:<hex>"`, `"sha1:<hex>"`, `"sha512:<hex>"`, or `"<algo>:auto"` |
| `checksum_url` | no | Explicit URL for the checksum file (overrides auto patterns); requires `checksum = "<algo>:auto"` |
| `checksum_secret_ref` | no | Typed Bearer credential reference used only for the explicitly configured `checksum_url` |
| `checksum_file_format` | no | `"sha256sum"` (default), `"bsd"`, `"raw"`, or `"json"`; requires `checksum = "<algo>:auto"` |
| `version_source` | no | HTTP only: `"go-json"` selects official-style Go release JSON to resolve a version and its artifact SHA-256 before installing. Requires `version`, `url` with `{version}`, `checksum = "sha256:auto"`, `checksum_url`, and `checksum_file_format = "json"`. |
| `version` | no | With HTTP `version_source = "go-json"`: `"latest"` (newest stable), `"1.27"` (newest stable patch in that Go line), or `"1.27.4"` (exact release). Otherwise unsupported on HTTP. |
| `signature_url` | no | GPG detached signature URL for verifying the checksum file; requires `checksum = "<algo>:auto"` and `signing_key` |
| `signature_secret_ref` | no | Typed Bearer credential reference used only for `signature_url` |
| `signing_key` | no | Required with `signature_url`; the GPG key URL or fingerprint pins the expected signer and is checked in an isolated keyring |
| `secret_ref` | no | Typed Bearer credential reference used only for the primary artifact request |
| `extract_to` | no | Extraction destination (default: `/usr/local/bin`) |
| `strip_components` | no | Remove this many leading archive path components. Applies equally to tar and zip; negative or empty results are rejected. |
| `entrypoints` | no (required for a pinned archive) | Map stable command names to relative files inside `extract_to`, e.g. `{ nvim = "bin/nvim" }`. Keys are launcher names and must be bare filenames: no path separators, drive prefixes, `.`/`..`, or empty names. A checksum authenticates the downloaded archive, not an extracted file, so a pinned archive without entrypoints cannot be observed or verified and is refused before download. |
| `link_dir` | no | Launcher directory. Defaults to `~/.local/bin` for user payloads and `/usr/local/bin` for system payloads. |
| `binary` | no | Installed filename for a direct asset, or payload name used by check/remove. HTTP/GitHub values must be a single filename; absolute, drive-qualified, traversal, and separator-containing values are rejected. |
| `portable_executable` | no | Explicit opt-in for a raw Windows `.exe` release binary. A standalone candidate requires `when = { os = ["windows"] }`; a shared GitHub candidate may instead select a Windows-only distribution whose asset and `binary` are both `.exe`. The file is copied, observed, and removed as a payload and is never run as an installer. |
| `scope` | no | Portable installation scope: `"user"` (default for user placement under XDG) or `"system"`. When set, supplies platform-native install and link defaults (`~/.local/share/depengine/tools/<tool>` + `~/.local/bin` for user scope, `/opt/depengine/tools/<tool>` + `/usr/local/bin` for system scope) without needing Unix paths in manifests. Explicit `extract_to`/`link_dir` override independently. |
| `sudo_required` | no | Boolean, default is **path-derived**: `false` when `extract_to` is inside the user's home (e.g. `~/.local/share/fonts`), `true` for system paths (e.g. the `/usr/local/bin` default). Set explicitly to override. |
A pinned archive (a literal checksum other than `<algo>:auto`) must declare
`entrypoints`; otherwise install refuses it as an unverifiable declaration
before any download, and observation of its destination or PATH entry is
`unknown` rather than present. An unpinned archive keeps presence-only
observation. Archives are extracted into private staging, validated, then
committed as one owned payload root. Elevated commits normalize owner uid 0 across the payload
tree without dereferencing symlinks, set only the root mode to 0755, and preserve
archive-derived modes on inner files and directories. Successful HTTP/GitHub
archive installs persist ownership in depengine state and in a reserved
`.depengine-owner.json` marker inside the payload root. Replacement and recursive
removal require the marker to match the tracked tool/method identity; an existing
destination or stale backup without matching filesystem ownership fails closed
before mutation. `Check` verifies payload files and launchers directly; `Remove`
deletes declared launchers and recursively removes only a root with both recorded
and filesystem ownership evidence. Legacy archive records without ownership
metadata fail closed and leave the destination untouched. Raw-binary removal
targets only the validated `binary` filename (or tool name) and preserves
`extract_to`.
`.msi`, `.pkg`, and `.dmg` remain rejected by `http`. A `.exe` is accepted only
with `portable_executable = true` and a `.exe` `binary` name. A standalone
candidate must declare `when = { os = ["windows"] }`; a shared GitHub candidate
may instead select a Windows-only distribution with a `.exe` asset and `.exe`
`binary`. This opt-in copies the executable as a raw payload; it does not launch
it or accept installer arguments. An `.exe` without this opt-in continues to
fail closed.

Do not embed credentials in HTTP(S) URLs (for example,
`https://token@example.com/file`). depengine rejects credential-bearing URLs so
secrets cannot leak through command arguments, diagnostics, state, or lock data.
For GitHub authentication, prefer `github.secret_ref` when the credential is
part of project intent. If no typed reference is declared, `GITHUB_TOKEN`,
`GH_TOKEN`, or an authenticated GitHub CLI remain valid fallbacks.
Authenticated asset downloads use the in-process HTTP backend so the token is
sent as an `Authorization` header rather than as a subprocess argument.


### Local/offline: install a vendored artifact

Use `local` when the payload lives inside the project rather than behind a
network URL:

```toml
[tools.mytool.local]
local_path  = "vendor/mytool"
checksum    = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
install_dir = "~/.local/bin"
```

`local_path` is required and is resolved against the directory containing the
project `schema.toml`, including when the method configuration originated in a
personal manifest layer. The portable plan/lock identity keeps only the
normalized project-relative path and checksum; the machine-specific absolute
project root is runtime metadata and is not persisted. Absolute paths, `..`,
backslashes, Windows drive prefixes, Windows-invalid/reserved path components
(including ADS-style `:` separators), and any symlink component are rejected.

| Field | Required | Description |
|-------|----------|-------------|
| `local_path` | yes | Project-relative vendored file. Raw files and `.zip`, `.tar`, `.tar.gz`, `.tgz` are supported offline. Platform installers and archive formats requiring external extraction backends are rejected. |
| `checksum` | no | Fixed `sha256:<64 hex>` digest. It is checked while resolving and rechecked immediately before materialization. `:auto` is not supported for local artifacts. |
| `install_dir` | no | Parent directory. The adapter owns only the child named after the tool. Defaults to `~/.local/bin` for raw files and `~/.local/opt` for archives. |
| `signature_path` | no | Project-relative detached GPG signature of the vendored file. Requires `signing_key`; the signature is verified before any install mutation and failures are fail-closed. |
| `signing_key` | no | GPG key URL or fingerprint identifying the expected signer. Requires `signature_path`. The vendored payload and signature are local, but `http://`/`https://` key URLs and fingerprint mode may use the network; use a `file://` key for a fully offline install. |

A raw file becomes `install_dir/<tool>`. An archive is extracted into
`install_dir/<tool>`, not directly into the shared parent. `remove` deletes only
that owned child. Archive installs reserve `.depengine-local-artifact.sha256`
at the archive root as a transactional provenance marker; an archive containing
that path is rejected. `Check` uses the marker to confirm the installed directory
came from the currently resolved vendored bytes. Without `signature_path` the
adapter uses only Go's standard-library filesystem and archive support; it
does not perform network I/O or invoke a subprocess. With `signature_path`
configured, install invokes `gpg` to verify the vendored bytes. Payload and
signature resolution remain local, but signing-key resolution may use the
network for HTTP(S) URLs or fingerprints; `file://` keeps the full install
offline. A missing `gpg`, an unresolvable key, or a bad signature fails before
anything is materialized. Archive recipes currently do not create PATH launchers
automatically, so choose an `install_dir`/payload layout appropriate for how the
tool will be invoked.

Local archive materialization is limited to 4 GiB of aggregate regular-file
payload data. The limit counts bytes as they are decompressed across all files;
an archive that exceeds it fails before the staged payload replaces the
installed destination.

### GitHub release assets

Some projects publish a different asset filename convention per architecture
(`amd64` vs `x86_64` vs `x64`, `arm64` vs `aarch64`, ...). Writing one `http`
method per spelling can require several near-identical blocks for a single
tool, one for each naming convention used by the upstream project.

`github` takes a repo and an asset filename **pattern** instead of a fixed
URL, resolves the latest release via the GitHub API, and matches the pattern
against the release's asset names. This avoids enumerating architecture
naming conventions in separate methods:

```toml
[tools.yq.github]
repo  = "mikefarah/yq"
asset = "yq_{os_any}_{arch_any}"

[tools.node_exporter.github]
repo  = "prometheus/node_exporter"      # "owner/repo", or a full github.com URL
asset = "node_exporter-{version}.linux-{arch_any}.tar.gz"
checksum   = "sha256:auto"
extract_to = "~/.local/bin"
strip_components = 1
entrypoints = { node_exporter = "node_exporter" }
link_dir = "~/.local/bin"
```

This single block replaces separate `http`/`http-arm64`/`http-armv7` blocks
for the same tool.

The pattern must match exactly one asset. Zero matches report every available
asset; multiple matches fail and list the ambiguous matches. depengine never
chooses the first result heuristically.

Private GitHub releases can use a typed credential reference:

```toml
[tools.private-cli.github]
repo = "acme/private-cli"
asset = "private-cli-{os_any}-{arch_any}.tar.gz"
secret_ref = { provider = "env", name = "PRIVATE_GITHUB_TOKEN" }
```

`secret_ref` contains the environment variable name, never the token value.
depengine resolves it when the candidate reaches GitHub release resolution or
execution. A declared reference fails closed when it is missing, empty, invalid,
or uses an unsupported provider; depengine does not silently replace that
explicit reference with ambient GitHub credentials. Without `secret_ref`, the
existing `GITHUB_TOKEN`, `GH_TOKEN`, and authenticated `gh` fallback remain
available.

| Field | Required | Description |
|-------|----------|--------------|
| `repo` | yes | `"owner/repo"` (or a full `https://github.com/owner/repo` URL) |
| `asset` | yes | Filename pattern matched against the release's real asset names (see placeholders below) |
| `release` | no | Named release tag to resolve instead of the latest release (e.g. `"nightly"` for a project's rolling pre-release). Defaults to `"latest"`. Mutually exclusive with `branch`. |
| `branch` | no | Literal branch name, for projects that tag a release identically to a branch (e.g. an `"unstable"` rolling build). **Does not query git branches/commits**: it resolves through the same GitHub release-by-tag API as `release`, while recording branch intent. Mutually exclusive with `release`. |
| `secret_ref` | no | Typed env-backed Bearer credential reference for GitHub release API resolution and GitHub asset download |

Every other field (`checksum`, `checksum_url`, `checksum_file_format`,
`signature_url`, `signing_key`, `extract_to`, `binary`, `sudo_required`,
`strip_components`, `entrypoints`, `link_dir`) has
the exact same meaning as on `http`: once the asset is resolved, `github`
downloads/verifies/extracts it exactly like `http` would.
For `repo` + `asset`, checksum and detached-signature metadata remains attached to
the resolved asset and is verified before extraction or installation mutates the
destination.
For a direct asset, `binary` is the installed filename. For an archive,
`binary` retains its existing payload-check meaning; use `entrypoints` for
stable commands whose files live below the archive root.

Latest releases, implicit or written as `release = "latest"`, can be pinned by
`depengine update`; installation using a pin resolves the asset only within
that release. Without a lock, the reached candidate resolves the current release. Explicit `release` and `branch` values are left unchanged. The method
name is canonically `github`, appears immediately before `http` in the default
order, and has no global `gh` alias. This order only ranks declared candidates;
it does not inject `github` automatically. A label such as `[tools.foo.gh]` is
valid only with `kind = "github"`.

`asset` supports three placeholders resolved by GitHub release asset matching
(they are not part of the regular placeholder table below, and are never
expanded to a single fixed value ahead of time: see the note at the end of
the [Placeholders](#placeholders) section):

- **`{arch_any}`**: matches any known spelling of the machine's
  architecture (e.g. on `x86_64`, also matches `amd64` or `x64` in the asset
  name).
- **`{os_any}`**: matches any known spelling of the machine's OS (e.g. on
  `darwin`, also matches `macos` or `osx`).
- **`{version}`**: the resolved release tag, matched with or without a
  leading `v` (covers both `v1.2.3` tags and `1.2.3`-named assets).

If no asset in the release matches the pattern, `depengine install` fails
with an error listing the assets found in that release. Adjust `asset` to a
matching pattern; depengine does not silently select a non-matching file.

### GitHub distributions

When one upstream publishes different artifacts per platform, a single
`github` method lists the common fields once plus one
`[[...github.distributions]]` table per supported host (see the
[`br` example](../schema.example.toml)). The list is exhaustive: with
`distributions` present there is no implicit base distribution. The
method-level `when`, when present, constrains every distribution further.

- Zero matching distributions → the method is ineligible on this host and the
  next method is tried.
- More than one matching distribution → manifest error before any GitHub call.
- An absent field inherits the base value; a declared scalar replaces it;
  `entrypoints` replaces the whole map.
- `distributions` is atomic across layers: redefining it replaces the whole
  list. Only `asset`, `checksum`, `checksum_url`, `checksum_file_format`,
  `signature_url`, `binary`, `entrypoints`, `strip_components`, and
  `extract_to` may be specialized per distribution.

`asset` also accepts an explicit regex, `asset = { regex = '...' }`, both as
the principal method field and inside distribution overrides, matched
with RE2, case-insensitively and anchored by depengine as `^(?:...)# `schema.toml` reference

This is the full reference for `schema.toml`. For setup and common commands,
start with the [README](../README.md#quick-start).

depengine currently accepts `schema_version = 1` only. The format is still
pre-freeze, so version 1 is not yet a permanent backward-compatibility promise.
See [file format compatibility](compatibility.md).

A schema declares **tools** and one or more **install methods** for each tool.
depengine tries candidates in configured priority order until one succeeds.
TOML declaration order does not choose that priority.

### Explicit candidates and closed order

The opt-in `candidates` and `candidate_order` fields use the same syntax in
project `[tools.NAME]`, manifest `[packages.NAME]`, and catalog recipes:

```toml
[tools.example]
candidates = [
  { kind = "go", label = "primary", config = { pkg = "example.org/tool" } },
  { kind = "native", config = { pkg = "tool" } },
]
candidate_order = [
  { kind = "go", label = "primary" },
  { kind = "native" },
]
```

Each entry is a complete method table with a `kind`, optional `label`, and
`config`; no native fallback is inferred. The identity is the pair of kind and
label. A candidate declared through `candidates` replaces the entire lower
candidate with that identity; an upper legacy declaration retains legacy
field-merge behavior. Other identities remain available, so `candidates = []`
does not remove lower candidates. An explicit `candidate_order` is an
exhaustive literal sequence, not a kind selector: an empty list selects no
candidates. It replaces a lower layer's order. Do not combine `candidates`
with legacy method declarations in one tool table, or `candidate_order` with
`method_prefer` or `method_only`. Legacy declarations without these fields
retain their existing v1 behavior.

`depengine migrate-preview --file FILE --kind project --isolated` prints a
read-only migration for an isolated project, personal manifest (`--kind
manifest`), or catalog recipe (`--kind recipe`). It translates supported
legacy methods and preserves tool metadata, defaults and candidate
configuration. When shorthand creates an inferred native fallback, the
shorthand remains in place and the preview adds a closed order instead of
falsifying the fallback's identity. The preview compares candidates and their
order for native managers and refuses cases it cannot establish as equivalent.
For a manifest used with a project, use `--kind manifest --project PROJECT`
with `--no-catalog` or explicit `--catalog ROOT` flags instead of `--isolated`.
Explicit catalog roots also include builtin recipes. The project may declare
methods and policy: the preview accepts them only when resolution preserves
the effective candidates, ordering, defaults, warnings and existing field and
candidate provenance in the supplied project, for the resolved tools and
default optional selection. It does not compare other projects, manifest or
catalog tools filtered out of that resolution, or alternate optional selections.
The new candidate order has its own provenance entry. Catalog recipes that
would be replaced or whose fallback would be excluded are refused.
`--isolated` confirms that no other layer contributes; it does not establish
safety in a layered project. Review the output and effective-diff notice.
Leading document comments are preserved. For named tool tables without an
existing method or candidate policy, internal comments are preserved byte for
byte by retaining the legacy methods and inserting only `candidate_order`.
Other internal-comment layouts are refused rather than moved. Preview output
may contain credentials; the closed order excludes future lower-layer candidates.
No files, state or locks are changed; a changed definition or catalog digest
may require a deliberate lock update.

Unless a section says "complete", examples below are fragments. Bare tool
assignments belong under `[tools]`; `[tools.NAME...]` examples assume the file
already contains `schema_version = 1`. See
[`schema.example.toml`](../schema.example.toml) for a larger complete example.

**On this page:**

- [Naming a tool](#naming-a-tool): simple names, per-manager names, ecosystem buckets
- [Custom sources](#custom-sources): git forks, manual builds, HTTP artifacts
- [Method reference](#method-reference): one-line syntax for every method
- [Hooks & dependencies](#hooks--dependencies): hooks before installation, tool-to-tool `requires`
- [Platform targeting](#platform-targeting): `when` conditions, multi-method fallback
- [Method control](#per-tool-method-control): `method_prefer`, `method_only`, tool-wide `version`
- [Placeholders](#placeholders): `{arch}`, `{os}`, `{latest}`, and more
- [Manifest merge rules](#manifest-merge-rules): how schema + personal manifest combine

---

## Complete copy-paste documents

These examples are complete files and are validated by the test suite.

### Minimal project schema (complete)

```toml
schema_version = 1

[tools]
simple = ["zsh", "bat"]
```

### GitHub release schema (complete)

```toml
schema_version = 1

[tools]
yq = { method_only = ["github"], github = { repo = "mikefarah/yq", asset = "yq_{os_any}_{arch_any}" } }
```

### Ordered candidates and hooks (complete)

```toml
schema_version = 1

[defaults]
method_order = ["native", "cargo", "github", "http"]

[tools]
myapp = { method_prefer = ["cargo"], pre_install = { run = ["test", "-x", "/usr/bin/cargo"] }, post_install = { run = ["myapp", "--version"] }, cargo = true }
```

### Personal manifest admitting new tools (complete)

```toml
schema_version = 1

[manifest]
allow_new_tools = true

[packages]
personal-tool = { git = { url = "https://github.com/example/personal-tool", depth = 1 } }
```

---

## Naming a tool

`depengine add ripgrep` adds `[tools.ripgrep]` to an existing schema without
installing anything or selecting a method. A catalog recipe or personal manifest
can supply its methods. Without one, the identity alone is inert: declare a
method explicitly, such as `native = "ripgrep"`, or supply a recipe. Run
`depengine why ripgrep --fields` with the same schema and catalog options to
inspect the effective candidates and their origins before installation.
`depengine add ripgrep --dry-run` prints the resulting schema without writing it.

Project fields take precedence over personal manifest fields, which take
precedence over catalog recipe fields. An empty identity does not override
methods supplied by a lower layer. This differs from `simple` below, which
declares a native method.

An Aqua registry entry is not a depengine recipe. `add` does not extract Aqua
metadata or generate one; using a delegate that supports Aqua is distinct from
translating the registry's platform, version and integrity rules.

### Simple tool (name = package everywhere)

```toml
simple = ["zsh", "bat", "kitty", "mpv"]
```

### Description (optional metadata)

```toml
[tools.ctpv]
description = "File previews for the lf file manager"
requires = ["file", "chafa"]
```

`description` is a literal string without control characters, accepted in
project tools, manifest packages and catalog recipes. It follows normal layer
precedence: project > personal manifest > catalog. Omission inherits the lower
layer; `description = ""` clears it. It does not select a method or change the
installed-state fingerprint. `why <tool>` (including JSON) and `catalog list`
show descriptions. Catalog recipe digests still cover the entire canonical
recipe, including this metadata, so a frozen catalog lock may need an update
after a recipe description changes. Descriptions are not interpolated.

### Package name varies per native manager

```toml
fd   = { apt = "fd-find" }                 # "fd" on all others
nvim = { pacman = "neovim", apt = "neovim" }
```

Native manager aliases are explicit candidates, not operating-system clans. Only uniquely identifying or explicitly disambiguated manager names are global method aliases. The shared `pkg` executable is not a global alias; `pkg_overrides = { pkg = "..." }` remains valid inside `native` for clans such as Termux and FreeBSD. On macOS, `brew` remains the default `native` provider; selecting MacPorts uses an explicit `port` method, for example `delta = { port = "git-delta", method_prefer = ["port"] }`. Use `method_only = ["port"]` for MacPorts without a Homebrew fallback, or `method_only = ["native"]` for the platform default. MacPorts does not change the host `macos` clan.

### Language ecosystem managers

```toml
organize = { pip = "organize-tool", pipx = "organize-tool" }
fzf      = { go  = "github.com/junegunn/fzf" }
lf       = { go  = "github.com/gokcehan/lf" }
```

### `true` shorthand and ecosystem buckets

When the package name equals the tool name, use `true` instead of repeating it.
Buckets expand to every method in an ecosystem at once.

| Bucket | Expansion |
|--------|-----------|
| `python = true` | `{ pip = true, pipx = true, uv = true }` |
| `node = true` | `{ npm = true, pnpm = true, bun = true }` |

```toml
ruff     = { python = true }   # ≡ { pip = "ruff", pipx = "ruff", uv = "ruff" }
prettier = { node = true }     # ≡ { npm = "prettier", pnpm = "prettier", bun = "prettier" }
```

> Explicit methods are **not** overridden by the bucket:
> `organize = { pip = "organize-tool", python = true }` keeps `pip` as
> `"organize-tool"` and only expands `pipx`/`uv`.
>
> Buckets also accept a package name string or a config map:
>
> ```toml
> organize = { python = "organize-tool" }
> # ≡ { pip = "organize-tool", pipx = "organize-tool", uv = "organize-tool" }
> ```
>
> `python = false` does not expand: the engine treats `python` as an
> unknown method and errors on `validate`. `all = true` does not exist:
> too imprecise, risks installing the wrong package from the wrong
> ecosystem.

---

## Custom sources

Generic `http` and `github` methods reject `.deb` artifacts because they do not
own dpkg package identity, observation, or removal. Use the dedicated `deb`
method below for Debian package lifecycles.

### Cargo with a custom git source

For forks or sources outside the official registry:

```toml
matugen = { cargo = { git = "https://github.com/InioX/matugen", rev = "0123456789abcdef" } }
```

Cargo Git installs accept exactly one of `branch`, `tag`, or `rev`; each of
those fields requires `git`. Registry installs can select a registry and exact
crate version:

```toml
ripgrep = { cargo = { pkg = "ripgrep", registry = "corp", version = "14.1.1" } }
```

`cargo.git` is mutually exclusive with `cargo.version` and `cargo.registry`.

Private HTTPS Cargo Git sources may declare
`secret_ref = { provider = "env", name = "PRIVATE_CARGO_TOKEN" }`. The URL
must be credential-free HTTPS. depengine uses the resolved value only for an
origin-scoped authenticated Git clone/fetch into a temporary checkout, then
runs `cargo install --path` against that checkout without the credential in
Cargo's environment or argv. An explicit missing or invalid reference fails
the candidate instead of falling back to ambient credentials.

Cargo also accepts typed build/profile options: `features = ["..."]`,
`no_default_features = true`, `bins = ["..."]`, `target = "<triple>"`, and
`root = "<path>"`. `root` is used consistently by install, check, and remove;
selected bins are verified from `cargo install --list`.

For Go tools, `version` selects the suffix passed to `go install` instead of
the default `@latest`:

```toml
stringer = { go = { pkg = "golang.org/x/tools/cmd/stringer", version = "v0.36.0" } }
```

### Git: clone + manual build

```toml
ctpv = { git = { url = "https://github.com/NikitaIvanovV/ctpv", build = [{ run = ["make"] }, { run = ["sudo", "make", "install"] }] } }
```

| Field | Required | Description |
|-------|----------|--------------|
| `url` | yes | Git repository URL |
| `secret_ref` | no | Env-backed Bearer credential reference for a credential-free HTTPS URL; scoped to that HTTPS origin for clone, fetch, and recursive submodules. Missing or invalid secrets fail the candidate. |
| `build` | no | Command `{ run = ["program", "arg", ...] }`, or a list of commands, run in the cloned directory. Legacy strings remain POSIX `sh -c` shorthand. |
| `branch` | no | Branch to clone; mutually exclusive with `tag` and `rev` |
| `tag` | no | Tag to clone; mutually exclusive with `branch` and `rev` |
| `rev` | no | Exact Git revision/commit to fetch and check out detached |
| `depth` | no | Non-negative clone/fetch depth as an integer or numeric string: `1` is the default; `0` requests full history |
| `submodules` | no | Run `git submodule update --init --recursive` after the selected revision is checked out |
| `extract_to` | no | Directory to copy build artifacts into |
| `artifact` | no | File or directory inside the clone to copy to `extract_to`; defaults to the clone root |
| `binary` | no | Binary name for check/remove; required for removal from shared directories |
| `managed_paths` | no | Absolute paths owned by the recipe; all must exist for `Check`, and removal deletes only these exact targets |

Revision-aware verification is available when `extract_to` retains the clone root (the default or root artifact) and `managed_paths` is not active: depengine observes the checkout's actual HEAD commit. If that declared checkout exists but its Git metadata or HEAD cannot be verified, observation is broken rather than silently treated as absence. For a single installed binary with `extract_to` and `binary`, **clean Go builds** with embedded `vcs.revision` and `vcs.modified=false` also expose the installed commit, even after the temporary clone is removed. Set `-buildvcs=true` in `go build` to require VCS stamping. Unstamped, modified or non-Go binaries retain presence-only semantics. The revision is not a signature or proof of the remote publisher's identity; other non-root and managed-path artifacts remain presence-only.

On upgrade, a Git method detaches its tracked target to a sibling
`<target>.depengine-old` path before building the replacement. A failed build,
install, or verification restores the old target; a successful replacement
removes the backup after the new state is durable. `managed_paths` entries are
detached individually. Windows keeps the ordinary remove-then-install path
because a running executable cannot be renamed there. Single-file Git artifacts
are staged and renamed atomically instead of deleting the destination first.

For example, set `secret_ref = { provider = "env", name = "PRIVATE_GIT_TOKEN" }`
on a Git method that clones a private HTTPS repository. depengine passes the
token only through the Git child process environment. It is absent from argv,
logs, plans, lockfiles, reports, and state. Redirects are disabled for that
credential-scoped origin to prevent forwarding the token to another origin.
Typed Git authentication cannot be combined with a `{latest}` URL because that
placeholder is resolved before execution without access to the runtime secret.
Without `secret_ref`, Git keeps its existing credential-helper and ambient
credential behavior.

### Debian packages: install and track a `.deb`

Use the dedicated `deb` method so depengine can inspect package metadata,
verify configured identity, and persist the exact package/version/architecture
for observation and removal:

```toml
fastfetch = { deb = {
  url = "https://github.com/fastfetch-cli/fastfetch/releases/download/{latest}/fastfetch-linux-amd64.deb",
  pkg = "fastfetch",
  architecture = "amd64",
  checksum = "sha256:auto",
  when = { distro_family = ["debian", "mint"], arch = ["x86_64"] }
} }
```

`pkg`, `version`, and `architecture` are optional expected values; when supplied,
each must match package metadata before dpkg is invoked. Metadata is recorded
after installation and used to refuse removal if the installed identity has
changed. The adapter requires `dpkg`, `dpkg-deb`, and `dpkg-query`.

`.deb` is a distribution-specific package format, not a portable Linux
binary. The `deb` method accepts a generic `.deb` automatically on Debian-family
targets (including the separate `mint` clan). On native Termux, a `.deb` built
specifically for Termux must be scoped explicitly with
`when = { distro_family = ["termux"] }` or `distro_id = ["termux"]` so a
Debian/Ubuntu package is not mistaken for a Termux package merely because both
environments provide `apt`/`dpkg`. A `proot-distro` Debian/Ubuntu guest is
detected as that guest distro and follows the normal Debian-family rule. Other
non-Debian targets reject `.deb` by default; an exact
`distro_family`/`distro_id` condition acts as an explicit author override for a
package known to be built for that target. CPU architecture remains a separate
compatibility requirement; hard-coded `amd64`/`arm64` artifacts should also be
gated with `when.arch` (or expressed through the appropriate architecture
mapping/placeholders).

### HTTP: download and extract an artifact (archive or binary)

```toml
fastfetch = { http = {
  url = "https://github.com/fastfetch-cli/fastfetch/releases/download/{latest}/fastfetch-linux-amd64.tar.gz",
  checksum = "sha256:auto",
  when = { distro_family = ["debian", "mint"], arch = ["x86_64"] }
} }
```

For HTTP requests that require Bearer authentication, add typed references to
environment variables for the exact request purpose:

```toml
[tools.private-tool.http]
url = "https://downloads.example.com/private-tool.tar.gz"
secret_ref = { provider = "env", name = "PRIVATE_TOOL_TOKEN" }
checksum = "sha256:auto"
checksum_url = "https://downloads.example.com/private-tool.tar.gz.sha256"
checksum_secret_ref = { provider = "env", name = "PRIVATE_TOOL_CHECKSUM_TOKEN" }
signature_url = "https://downloads.example.com/private-tool.tar.gz.sha256.sig"
signature_secret_ref = { provider = "env", name = "PRIVATE_TOOL_SIGNATURE_TOKEN" }
signing_key = "release-key-2026"
```

`secret_ref`, `checksum_secret_ref`, and `signature_secret_ref` each contain
exactly `provider` and `name`. The supported provider is `env`; `name` is the
environment variable name, not the token itself. depengine resolves references
only when this HTTP candidate reaches real execution. Missing, empty, invalid,
or unsupported references fail this candidate so another configured method can
be tried. Values remain in process memory and authenticated requests use the
in-process Go HTTP backend.

Credentials are request-specific. `secret_ref` authenticates only the primary
artifact request, `checksum_secret_ref` only an explicitly configured
`checksum_url`, and `signature_secret_ref` only `signature_url`. depengine never
implicitly forwards the primary artifact credential to checksum/signature
sidecars or to an automatically inferred checksum URL.

Any URL that receives one of these Bearer credentials must use HTTPS. depengine
rejects explicit remote `http://` URLs during validation and rechecks the
resolved URL immediately before attaching the Authorization header, so a
`repo` + `asset` resolution cannot bypass the rule. The only plaintext
exception is the local loopback interface (`localhost`, `127.0.0.0/8`, or
`::1`). Unauthenticated HTTP downloads are unaffected.

The same three typed Bearer references are available on `appimage`, `android`,
and `msi`, because those methods delegate artifact transfer to the HTTP
transport. With a direct `url`, `secret_ref` authenticates that artifact
request. With `repo` + `asset`, depengine still performs release discovery
through the existing public GitHub resolution path; the wrapper `secret_ref`
is applied only after the asset URL has been resolved. Use the `github` method
when authenticated GitHub release API resolution is required.

> `checksum` accepts a literal hash (`sha256:...`) or `:auto` (automatic
> resolution). `:auto` verifies artifact integrity against the fetched checksum,
> but an unsigned checksum sidecar is Trust On First Use and does not authenticate
> the hash source.
> Without `checksum_url`, depengine may infer a sidecar from the artifact URL;
> that same-host hash has the same limitation. A valid detached GPG signature
> checked with the configured `signing_key` authenticates the checksum file to
> that trusted key. A literal checksum avoids mutable sidecar lookup. Use
> `sudo_required = false` if root isn't needed.
>
> **If `checksum` is omitted entirely, the file is installed with no
> integrity check at all.** Treat that the same as any other
> arbitrary-code-execution risk in the schema.
>
For a JSON checksum source (`checksum_file_format = "json"`), depengine traverses
nested JSON objects/arrays, matching a **unique** object with `filename` equal
to the downloaded artifact's exact filename and a field matching the declared
hash algorithm (for example `sha256`). Missing, duplicated, malformed or
incorrect-length hashes fail closed. JSON checksum metadata is not itself a
signature; when obtained over HTTPS, integrity is anchored in the publisher
endpoint and its TLS trust unless a detached signature is configured.

For example, the curated `golang` recipe uses publisher metadata, so users
can select a version without editing download URLs or checksums:

```toml
schema_version = 1
[tools.golang]
method_only = ["http"]  # choose the version-aware archive rather than native packages
[tools.golang.http-linux-x64]
kind = "http"
version = "1.27"  # latest stable patch in 1.27; also accepts "latest" or "1.27.4"
```

Version resolution reads the configured official-style Go JSON index, selects
only stable releases, matches the versioned artifact filename, and captures the
exact SHA-256 into the resolved plan. The v2 lock stores that concrete URL,
version and hash; frozen installation uses the stored plan rather than
re-querying the moving index. Other publishers can already use JSON checksum
metadata with `filename` and algorithm-named digest fields, but a generic
version-index vocabulary is not yet implemented. A checksum discovered at
resolution remains dependent on the source's trustworthiness (HTTPS/TOFU),
not a publisher signature or independently authenticated digest. Go's version source is an
explicit provider; it must not be silently applied to other tools.

For Debian package compatibility and target rules, see the dedicated [`deb` method](#debian-packages-install-and-track-a-deb). Generic HTTP downloads do not install or remove `.deb` packages.

| Field | Required | Description |
|-------|----------|--------------|
| `url` or `repo` + `asset` | yes | Exactly one artifact source. Literal URLs support runtime URL placeholders such as `{latest}`, `{arch}`, and `{os}`. `repo` + `asset` uses GitHub release asset matching. |
| `release` | no | Named GitHub release tag for `repo` + `asset` |
| `branch` | no | GitHub release tag expressing rolling-branch intent; when set, it takes precedence over `release` |
| `checksum` | no | `"sha256:<hex>"`, `"md5:<hex>"`, `"sha1:<hex>"`, `"sha512:<hex>"`, or `"<algo>:auto"` |
| `checksum_url` | no | Explicit URL for the checksum file (overrides auto patterns); requires `checksum = "<algo>:auto"` |
| `checksum_secret_ref` | no | Typed Bearer credential reference used only for the explicitly configured `checksum_url` |
| `checksum_file_format` | no | `"sha256sum"` (default), `"bsd"`, `"raw"`, or `"json"`; requires `checksum = "<algo>:auto"` |
| `version_source` | no | HTTP only: `"go-json"` selects official-style Go release JSON to resolve a version and its artifact SHA-256 before installing. Requires `version`, `url` with `{version}`, `checksum = "sha256:auto"`, `checksum_url`, and `checksum_file_format = "json"`. |
| `version` | no | With HTTP `version_source = "go-json"`: `"latest"` (newest stable), `"1.27"` (newest stable patch in that Go line), or `"1.27.4"` (exact release). Otherwise unsupported on HTTP. |
| `signature_url` | no | GPG detached signature URL for verifying the checksum file; requires `checksum = "<algo>:auto"` and `signing_key` |
| `signature_secret_ref` | no | Typed Bearer credential reference used only for `signature_url` |
| `signing_key` | no | Required with `signature_url`; the GPG key URL or fingerprint pins the expected signer and is checked in an isolated keyring |
| `secret_ref` | no | Typed Bearer credential reference used only for the primary artifact request |
| `extract_to` | no | Extraction destination (default: `/usr/local/bin`) |
| `strip_components` | no | Remove this many leading archive path components. Applies equally to tar and zip; negative or empty results are rejected. |
| `entrypoints` | no (required for a pinned archive) | Map stable command names to relative files inside `extract_to`, e.g. `{ nvim = "bin/nvim" }`. Keys are launcher names and must be bare filenames: no path separators, drive prefixes, `.`/`..`, or empty names. A checksum authenticates the downloaded archive, not an extracted file, so a pinned archive without entrypoints cannot be observed or verified and is refused before download. |
| `link_dir` | no | Launcher directory. Defaults to `~/.local/bin` for user payloads and `/usr/local/bin` for system payloads. |
| `binary` | no | Installed filename for a direct asset, or payload name used by check/remove. HTTP/GitHub values must be a single filename; absolute, drive-qualified, traversal, and separator-containing values are rejected. |
| `portable_executable` | no | Explicit opt-in for a raw Windows `.exe` release binary. A standalone candidate requires `when = { os = ["windows"] }`; a shared GitHub candidate may instead select a Windows-only distribution whose asset and `binary` are both `.exe`. The file is copied, observed, and removed as a payload and is never run as an installer. |
| `scope` | no | Portable installation scope: `"user"` (default for user placement under XDG) or `"system"`. When set, supplies platform-native install and link defaults (`~/.local/share/depengine/tools/<tool>` + `~/.local/bin` for user scope, `/opt/depengine/tools/<tool>` + `/usr/local/bin` for system scope) without needing Unix paths in manifests. Explicit `extract_to`/`link_dir` override independently. |
| `sudo_required` | no | Boolean, default is **path-derived**: `false` when `extract_to` is inside the user's home (e.g. `~/.local/share/fonts`), `true` for system paths (e.g. the `/usr/local/bin` default). Set explicitly to override. |
A pinned archive (a literal checksum other than `<algo>:auto`) must declare
`entrypoints`; otherwise install refuses it as an unverifiable declaration
before any download, and observation of its destination or PATH entry is
`unknown` rather than present. An unpinned archive keeps presence-only
observation. Archives are extracted into private staging, validated, then
committed as one owned payload root. Elevated commits normalize owner uid 0 across the payload
tree without dereferencing symlinks, set only the root mode to 0755, and preserve
archive-derived modes on inner files and directories. Successful HTTP/GitHub
archive installs persist ownership in depengine state and in a reserved
`.depengine-owner.json` marker inside the payload root. Replacement and recursive
removal require the marker to match the tracked tool/method identity; an existing
destination or stale backup without matching filesystem ownership fails closed
before mutation. `Check` verifies payload files and launchers directly; `Remove`
deletes declared launchers and recursively removes only a root with both recorded
and filesystem ownership evidence. Legacy archive records without ownership
metadata fail closed and leave the destination untouched. Raw-binary removal
targets only the validated `binary` filename (or tool name) and preserves
`extract_to`.
`.msi`, `.pkg`, and `.dmg` remain rejected by `http`. A `.exe` is accepted only
with `portable_executable = true` and a `.exe` `binary` name. A standalone
candidate must declare `when = { os = ["windows"] }`; a shared GitHub candidate
may instead select a Windows-only distribution with a `.exe` asset and `.exe`
`binary`. This opt-in copies the executable as a raw payload; it does not launch
it or accept installer arguments. An `.exe` without this opt-in continues to
fail closed.

Do not embed credentials in HTTP(S) URLs (for example,
`https://token@example.com/file`). depengine rejects credential-bearing URLs so
secrets cannot leak through command arguments, diagnostics, state, or lock data.
For GitHub authentication, prefer `github.secret_ref` when the credential is
part of project intent. If no typed reference is declared, `GITHUB_TOKEN`,
`GH_TOKEN`, or an authenticated GitHub CLI remain valid fallbacks.
Authenticated asset downloads use the in-process HTTP backend so the token is
sent as an `Authorization` header rather than as a subprocess argument.


### Local/offline: install a vendored artifact

Use `local` when the payload lives inside the project rather than behind a
network URL:

```toml
[tools.mytool.local]
local_path  = "vendor/mytool"
checksum    = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
install_dir = "~/.local/bin"
```

`local_path` is required and is resolved against the directory containing the
project `schema.toml`, including when the method configuration originated in a
personal manifest layer. The portable plan/lock identity keeps only the
normalized project-relative path and checksum; the machine-specific absolute
project root is runtime metadata and is not persisted. Absolute paths, `..`,
backslashes, Windows drive prefixes, Windows-invalid/reserved path components
(including ADS-style `:` separators), and any symlink component are rejected.

| Field | Required | Description |
|-------|----------|-------------|
| `local_path` | yes | Project-relative vendored file. Raw files and `.zip`, `.tar`, `.tar.gz`, `.tgz` are supported offline. Platform installers and archive formats requiring external extraction backends are rejected. |
| `checksum` | no | Fixed `sha256:<64 hex>` digest. It is checked while resolving and rechecked immediately before materialization. `:auto` is not supported for local artifacts. |
| `install_dir` | no | Parent directory. The adapter owns only the child named after the tool. Defaults to `~/.local/bin` for raw files and `~/.local/opt` for archives. |
| `signature_path` | no | Project-relative detached GPG signature of the vendored file. Requires `signing_key`; the signature is verified before any install mutation and failures are fail-closed. |
| `signing_key` | no | GPG key URL or fingerprint identifying the expected signer. Requires `signature_path`. The vendored payload and signature are local, but `http://`/`https://` key URLs and fingerprint mode may use the network; use a `file://` key for a fully offline install. |

A raw file becomes `install_dir/<tool>`. An archive is extracted into
`install_dir/<tool>`, not directly into the shared parent. `remove` deletes only
that owned child. Archive installs reserve `.depengine-local-artifact.sha256`
at the archive root as a transactional provenance marker; an archive containing
that path is rejected. `Check` uses the marker to confirm the installed directory
came from the currently resolved vendored bytes. Without `signature_path` the
adapter uses only Go's standard-library filesystem and archive support; it
does not perform network I/O or invoke a subprocess. With `signature_path`
configured, install invokes `gpg` to verify the vendored bytes. Payload and
signature resolution remain local, but signing-key resolution may use the
network for HTTP(S) URLs or fingerprints; `file://` keeps the full install
offline. A missing `gpg`, an unresolvable key, or a bad signature fails before
anything is materialized. Archive recipes currently do not create PATH launchers
automatically, so choose an `install_dir`/payload layout appropriate for how the
tool will be invoked.

Local archive materialization is limited to 4 GiB of aggregate regular-file
payload data. The limit counts bytes as they are decompressed across all files;
an archive that exceeds it fails before the staged payload replaces the
installed destination.

### GitHub release assets

Some projects publish a different asset filename convention per architecture
(`amd64` vs `x86_64` vs `x64`, `arm64` vs `aarch64`, ...). Writing one `http`
method per spelling can require several near-identical blocks for a single
tool, one for each naming convention used by the upstream project.

`github` takes a repo and an asset filename **pattern** instead of a fixed
URL, resolves the latest release via the GitHub API, and matches the pattern
against the release's asset names. This avoids enumerating architecture
naming conventions in separate methods:

```toml
[tools.yq.github]
repo  = "mikefarah/yq"
asset = "yq_{os_any}_{arch_any}"

[tools.node_exporter.github]
repo  = "prometheus/node_exporter"      # "owner/repo", or a full github.com URL
asset = "node_exporter-{version}.linux-{arch_any}.tar.gz"
checksum   = "sha256:auto"
extract_to = "~/.local/bin"
strip_components = 1
entrypoints = { node_exporter = "node_exporter" }
link_dir = "~/.local/bin"
```

This single block replaces separate `http`/`http-arm64`/`http-armv7` blocks
for the same tool.

The pattern must match exactly one asset. Zero matches report every available
asset; multiple matches fail and list the ambiguous matches. depengine never
chooses the first result heuristically.

Private GitHub releases can use a typed credential reference:

```toml
[tools.private-cli.github]
repo = "acme/private-cli"
asset = "private-cli-{os_any}-{arch_any}.tar.gz"
secret_ref = { provider = "env", name = "PRIVATE_GITHUB_TOKEN" }
```

`secret_ref` contains the environment variable name, never the token value.
depengine resolves it when the candidate reaches GitHub release resolution or
execution. A declared reference fails closed when it is missing, empty, invalid,
or uses an unsupported provider; depengine does not silently replace that
explicit reference with ambient GitHub credentials. Without `secret_ref`, the
existing `GITHUB_TOKEN`, `GH_TOKEN`, and authenticated `gh` fallback remain
available.

| Field | Required | Description |
|-------|----------|--------------|
| `repo` | yes | `"owner/repo"` (or a full `https://github.com/owner/repo` URL) |
| `asset` | yes | Filename pattern matched against the release's real asset names (see placeholders below) |
| `release` | no | Named release tag to resolve instead of the latest release (e.g. `"nightly"` for a project's rolling pre-release). Defaults to `"latest"`. Mutually exclusive with `branch`. |
| `branch` | no | Literal branch name, for projects that tag a release identically to a branch (e.g. an `"unstable"` rolling build). **Does not query git branches/commits**: it resolves through the same GitHub release-by-tag API as `release`, while recording branch intent. Mutually exclusive with `release`. |
| `secret_ref` | no | Typed env-backed Bearer credential reference for GitHub release API resolution and GitHub asset download |

Every other field (`checksum`, `checksum_url`, `checksum_file_format`,
`signature_url`, `signing_key`, `extract_to`, `binary`, `sudo_required`,
`strip_components`, `entrypoints`, `link_dir`) has
the exact same meaning as on `http`: once the asset is resolved, `github`
downloads/verifies/extracts it exactly like `http` would.
For `repo` + `asset`, checksum and detached-signature metadata remains attached to
the resolved asset and is verified before extraction or installation mutates the
destination.
For a direct asset, `binary` is the installed filename. For an archive,
`binary` retains its existing payload-check meaning; use `entrypoints` for
stable commands whose files live below the archive root.

Latest releases, implicit or written as `release = "latest"`, can be pinned by
`depengine update`; installation using a pin resolves the asset only within
that release. Without a lock, the reached candidate resolves the current release. Explicit `release` and `branch` values are left unchanged. The method
name is canonically `github`, appears immediately before `http` in the default
order, and has no global `gh` alias. This order only ranks declared candidates;
it does not inject `github` automatically. A label such as `[tools.foo.gh]` is
valid only with `kind = "github"`.

`asset` supports three placeholders resolved by GitHub release asset matching
(they are not part of the regular placeholder table below, and are never
expanded to a single fixed value ahead of time: see the note at the end of
the [Placeholders](#placeholders) section):

- **`{arch_any}`**: matches any known spelling of the machine's
  architecture (e.g. on `x86_64`, also matches `amd64` or `x64` in the asset
  name).
- **`{os_any}`**: matches any known spelling of the machine's OS (e.g. on
  `darwin`, also matches `macos` or `osx`).
- **`{version}`**: the resolved release tag, matched with or without a
  leading `v` (covers both `v1.2.3` tags and `1.2.3`-named assets).

If no asset in the release matches the pattern, `depengine install` fails
with an error listing the assets found in that release. Adjust `asset` to a
matching pattern; depengine does not silently select a non-matching file.

### GitHub distributions

When one upstream publishes different artifacts per platform, a single
`github` method lists the common fields once plus one
`[[...github.distributions]]` table per supported host (see the
[`br` example](../schema.example.toml)). The list is exhaustive: with
`distributions` present there is no implicit base distribution. The
method-level `when`, when present, constrains every distribution further.

- Zero matching distributions → the method is ineligible on this host and the
  next method is tried.
- More than one matching distribution → manifest error before any GitHub call.
- An absent field inherits the base value; a declared scalar replaces it;
  `entrypoints` replaces the whole map.
- `distributions` is atomic across layers: redefining it replaces the whole
  list. Only `asset`, `checksum`, `checksum_url`, `checksum_file_format`,
  `signature_url`, `binary`, `entrypoints`, `strip_components`, and
  `extract_to` may be specialized per distribution.

`asset` also accepts an explicit regex, `asset = { regex = '...' }`, both as
the principal method field and inside distribution overrides, matched
with RE2, case-insensitively and . `{version}`,
`{arch_any}`, and `{os_any}` expand to the same escaped groups as in literal
patterns; everything else is regex. Invalid expressions, zero matches, and
multiple matches are all errors: never heuristics, ordering, or scoring.
The full contract lives in [`github-distributions`](specs/github-distributions.md).

---

### Container: pull an image via docker/podman

`container` pulls an image into the local image store. It does not create a
PATH shim or modify shell configuration. Use it for images invoked through
`docker run` or `podman run`, not for commands expected to exist directly on
PATH.

```toml
[tools.obsidian.container]
manager = "podman"
source  = "lscr.io/linuxserver/obsidian"
tag     = "latest"
```

| Field | Required | Description |
|-------|----------|--------------|
| `manager` | yes | `"docker"` or `"podman"`: picks which binary to drive. Not auto-detected: both can be installed on the same host at once, so guessing which one a given tool wants isn't safe. |
| `source` | yes | The image reference (registry/repo), without the tag. |
| `tag` | no | Defaults to `"latest"`. |
| `digest` | no | Immutable `sha256:<64 hex>` identity; mutually exclusive with `tag`. |
| `platform` | no | OCI platform selector `os/arch[/variant]`, e.g. `linux/amd64` or `linux/arm64/v8`. Applied to pull and verified from image metadata. |
| `auth_username` | with `secret_ref` | Registry account name used for authenticated tag resolution and pull. Colons and control characters are invalid. |
| `secret_ref` | with `auth_username` | Env-backed registry password or token reference. The value is resolved only for registry tag resolution and the reached pull; secret material is not written to the lock. |

For a private registry, declare both authentication fields:

```toml
[tools.private-image.container]
manager = "podman"
source = "registry.example.com/team/tool"
auth_username = "ci-user"
secret_ref = { provider = "env", name = "REGISTRY_TOKEN" }
```

The credential is supplied through a temporary registry auth file scoped to
the registry in `source`, and that file is removed after the pull. Docker uses
an isolated client configuration for the pull; Podman uses an isolated auth
file. No `login` command is run. Docker maps an unqualified `source` to the
Docker Hub auth entry. An authenticated Podman pull requires a registry prefix
such as `docker.io/team/tool`, because Podman may resolve short names through
local registry aliases. An explicit reference fails if the environment
variable is missing or empty. For a mutable `tag`, first install and
`depengine update` also use the credential while resolving the tag through the
registry API; authenticated token exchange is refused over plaintext HTTP
except for loopback test/development registries.

`source` is the repository only: tags and digests belong to separate resolved identity fields and are rejected when embedded in `source`. Registry ports such as `registry.example:5000/team/tool` remain valid. Invalid tag syntax is rejected before invoking Docker/Podman.

A mutable `tag` (including implicit `latest`) is recorded in `depengine.lock`
with its resolved OCI manifest digest. Once the lock is applied, checks, pulls,
and removal use `<source>@<digest>` while the original tag remains the requested
intent used for frozen drift detection. An explicit schema `digest` needs no
additional lock pin. Without a lock pin, a tag check falls back to
`<manager> images -q <source>:<tag>`.

---

### AppImage: portable `.AppImage` binaries

`appimage` resolves and downloads a `.AppImage` artifact using the same
artifact-source, checksum, signature, retry, and cache semantics as `http`,
then does the AppImage-specific
part `http` doesn't: installing under a **stable** name instead of the
versioned filename the release asset ships with (e.g.
`Obsidian-1.5.3.AppImage` → `obsidian`), and optionally writing a
`.desktop` launcher.

```toml
[tools.obsidian.appimage]
repo    = "obsidianmd/obsidian-releases"
asset   = "Obsidian-{version}.AppImage"
desktop = true
# install_dir defaults to ~/.local/bin (user-scope)
```

| Field | Required | Description |
|-------|----------|--------------|
| `url` or `repo` + `asset` | yes | Exactly one artifact source. `repo` + `asset` supports `{version}`, `{arch_any}` and `{os_any}`. Latest releases, implicit or written as `release = "latest"`, can be pinned by `depengine update`; installation using a pin resolves the asset only within that release, and a `{latest}` placeholder in a literal `url` can be pinned the same way. Explicit `release` and `branch` values are left unchanged and are not pinned. |
| `install_dir` | no | Destination directory. Defaults to `~/.local/bin` (user-scope). There is no separate `system = true` boolean: pointing this at a system path (e.g. `/usr/local/bin`) is how a system-wide install is requested, and `sudo_required` is derived from the path the same way `http` derives it from `extract_to`. |
| `binary` | no | Final executable name. Defaults to the tool's name. |
| `scope` | no | Portable installation scope: `"user"` (default) or `"system"`. When set, supplies platform-native install root defaults (`~/.local/share/depengine/tools/<tool>` for user scope) while the adapter creates a PATH link in `~/.local/bin`. |
| `desktop` | no | When `true`, also writes `~/.local/share/applications/<binary>.desktop` (a minimal, valid launcher pointing at the installed binary). Always user-scope, regardless of `install_dir`. |
The artifact source must resolve to a filename ending in `.AppImage`; other formats are rejected during validation and again at the adapter boundary.

Shared artifact fields such as `checksum`, `checksum_url`, `signature_url`,
`signing_key`, `sudo_required`, `secret_ref`, `checksum_secret_ref`, and
`signature_secret_ref` keep the same meaning because the download is delegated
to the `http` adapter. For `repo` + `asset`, those secret references apply to
the resolved artifact and explicit sidecar downloads only; they do not
authenticate GitHub release API discovery. `extract_to` is intentionally not accepted:
`install_dir` is the AppImage destination contract and accepting both would make
`extract_to` appear configurable while the adapter overrides it.

`Check` looks for `install_dir/<binary>`: the resolved *stable* name, not
the downloaded filename. `Remove` deletes that file and, if `desktop` was
set, its `.desktop` entry.

---

### Android: hand a `.apk` to Termux's package installer

`android` resolves and downloads a `.apk` artifact with the same artifact-source,
checksum, signature, retry, and cache semantics as `http`/`appimage`, then does
the one thing neither of those can:
hand the file to Android's own package installer via `termux-open` (from
the `termux-api` package. It needs the companion **Termux:API** app installed
too). Runs entirely inside [Termux](https://termux.dev/); see
[`is_android`](#platform-targeting) for how to gate a candidate to it.

```toml
[tools.obsidian.android]
repo = "obsidianmd/obsidian-releases"
asset = "obsidian-{version}-android.apk"
when = { is_android = true }
```

| Field | Required | Description |
|-------|----------|--------------|
| `url` or `repo` + `asset` | yes | Exactly one artifact source; GitHub matching composes with Android dispatch. |

The artifact source must resolve to a filename ending in `.apk`; other formats are rejected before download/dispatch.

Shared transport/integrity fields (`checksum`, `checksum_url`,
`signature_url`, `signing_key`, `secret_ref`, `checksum_secret_ref`,
`signature_secret_ref`, ...) keep the same meaning. For `repo` + `asset`,
the typed references authenticate only the resolved artifact and explicit
sidecar downloads, not GitHub release API discovery. There is no
`install_dir`/`binary`/`extract_to` field here, unlike `appimage`, and
archive-only placement fields (`strip_components`, `entrypoints`,
`link_dir`) are rejected. The `.apk` always lands under a fixed,
depengine-owned cache directory named `<tool>.apk`; it's never meant to end
up on `PATH`.

**What "installed" means here:** success means "handed to the Android
package installer", not "installed": a human still has to tap through the
installer's prompt, asynchronously and outside depengine's process.
`Check` can only confirm the `.apk` was downloaded and dispatched before
(same file-existence logic as `appimage`), never that the app is actually
present on the system: Termux has no reliable `pm list packages` without
root/adb. There is no automated `Remove`, for the same reason: deleting the
cached `.apk` would not uninstall the app and would misleadingly suggest it
did.

---

## Method reference

Manager-specific options are typed instead of passed through as arbitrary
arguments. WinGet supports `version`, `source`, `scope`, `architecture`, and an
allow-listed `installer_type`. Scoop supports `version`, `bucket`, `scope`, and
`architecture`. Chocolatey supports `version`, `prerelease`, `source`, and
`architecture`. The `scoop` method expresses Scoop package semantics; runtime
choice remains internal to depengine. Snap supports confinement and structured
channel selection.

This keeps validation and non-interactive/safety flags under depengine's
control.

`git` custom installs may declare `managed_paths = ["/absolute/path", ...]`.
All paths must be absolute after `~` expansion. Filesystem roots, the whole
home directory, and broad shared directories are rejected. `Check` requires
every path and `Remove` deletes only those exact targets.

`container` keeps the repository in `source` and accepts either `tag` (default `latest`) or an immutable `digest`. `tag` and `digest` are mutually exclusive; digests currently use `sha256:<64 hex characters>`. Optional `platform = "os/arch[/variant]"` is passed to the pull operation and verified against local image metadata.

`flatpak` no longer assumes Flathub. `remote` selects and verifies the origin, `branch` is appended to the application ref (`APP//BRANCH`), and `scope = "user" | "system"` is applied consistently to check/install/remove. If `remote` is omitted, depengine leaves remote resolution to Flatpak rather than silently forcing `flathub`.

Flatpak application refs may include architecture and branch, for example
`app/org.example.App/x86_64/stable` or `org.example.App//stable`. If both a ref
and `branch` specify a branch, they must agree. When scope or ref components are
omitted, Flatpak may find multiple installations or refs; depengine refuses
ambiguous observations rather than choosing one. Named system installations
are not selectable by this method.

`snap` keeps `channel = "edge"`-style shorthand for risk-only selection
(`latest/edge`). For full channel identity, use `track`, optional `risk`
(default `stable`), and optional `branch`; depengine composes
`track/risk[/branch]`, preserving the branch in resolved install plans.
`channel` cannot be combined with the structured fields. V2 uses the complete
unfiltered `snap list` inventory to establish package presence/absence; a
successful empty result is absent only with snapd's documented
`No snaps are installed yet. Try 'snap install hello-world'.` stderr message.
The command's `Tracking` column is not always a complete channel: snapd 2.63
formats `track/risk/branch` as `track/risk/…`. The ellipsis is display
abbreviation, never channel identity. For such a row, depengine obtains the
full installed tracking value from `snap info <package>` and accepts it only
when the package identity and the `track/risk` prefix agree with the list row;
it rechecks the listed package, version, revision, and abbreviated tracking
value around that query. Invalid, inconsistent, or incomplete evidence is
`Unknown`, not channel drift.

A local snap is shown with tracking `-`; this means no tracked channel was
reported, not a channel named `-`. depengine does not mark `FieldChannel` as
known for that value, so it cannot create channel drift from it. For a full,
consistent channel, a mismatch is reported as `Drifted`; it does not authorize
automatic channel changes. A channel selector cannot serve as the immutable
target required by the destructive replacement journal. The executor fails
the unsupported transition before invoking candidate hooks or lazy
prerequisites; it never substitutes remove/install for an in-place channel
change. To reconcile tracking manually, operators may use
`snap switch --channel=<channel> <package>` (tracking only) or
`snap refresh --channel=<channel> <package>` (also refreshes the installed
revision), then rerun depengine observation. Automatic switching still needs
its own durable transaction and recovery contract; neither command is
executed by depengine for channel drift. Even with the recheck, a channel
branch changing under the same `track/risk` prefix and installed revision
between CLI queries is not detectable atomically; the inventory is not an
atomic lock or a guarantee against that race.


`msi` accepts exactly one artifact source (`url`, or `repo` + `asset`) plus
required `product_name` and optional `publisher`. Registry matching is exact;
install/remove use quiet `msiexec` operations, and reboot-required exit codes
are treated as successful installs. It accepts the same request-scoped
`secret_ref`, `checksum_secret_ref`, and `signature_secret_ref` transport as
`http`. With `repo` + `asset`, those credentials apply only to the resolved
artifact and explicit sidecar downloads; GitHub release API discovery remains
unauthenticated.

`macpkg` installs a macOS Installer package and tracks it by its required
`package_id` receipt identity. The package signature is verified with
`pkgutil --check-signature` before installation unless `allow_untrusted =
true` explicitly opts into an untrusted package (never infer that on the
user's behalf). Installation runs the fixed `installer -pkg … -target /`
argv through the elevation seam: never a shell. Removal is unsupported by
contract: Installer packages can run arbitrary scripts outside their
receipt, so depengine does not claim reversible removal.

`dmg` mounts a macOS disk image read-only at a controlled mount point with
no auto-open, validates that the required `app` (a plain `.app` bundle name
containing `Contents/Info.plist`) exists on the volume, and copies exactly
that bundle into the Applications directory for the portable `scope`
(default `user` → `~/Applications`, `system` → `/Applications` via the
elevation seam). The image is detached in every outcome. Removal deletes
only the exact owned bundle after re-validating its name and root; a
bundle path that is not a scoped Applications bundle is refused.
`extract_to`, `binary`, and `link_dir` are not accepted for these installer
methods.

One-line syntax for every supported method. All accept `when` (see
[Platform targeting](#platform-targeting)); methods with richer configuration
are described above or alongside their examples. `http` and `github` reject
installer-script payloads (`.sh`, `.bash`, `.zsh`, `.ksh`, `.ps1`, `.psm1`,
`.bat`, `.cmd`); declare the underlying artifact or a native package instead.

| Method | What it installs | Example |
|--------|-------------------|---------|
| `native` | Auto-detected distro manager (apt/pacman/dnf/brew/...) | `fd = { apt = "fd-find" }` |
| `cargo` | Cargo crates; exact `version`, named `registry`, or Git source with `branch`/`tag`/`rev` | `ripgrep = { cargo = { pkg = "ripgrep", registry = "corp", version = "14.1.1" } }` |
| `rustup` | Rust toolchains; `pkg` is the toolchain selector (`stable`, `beta`, `nightly`, `nightly-2026-11-08`, or an exact release such as `1.83.0`), optional install-time `profile` (`minimal`, `default`, `complete`) | `rust = { rustup = { pkg = "1.83.0", profile = "minimal" } }` |
| `go` | Go package path via `go install`; exact `version` avoids `@latest` | `stringer = { go = { pkg = "golang.org/x/tools/cmd/stringer", version = "v0.36.0" } }` |
| `pip` | Python packages; optional exact `version`, verified with `pip show` | `ruff = { pip = { pkg = "ruff", version = "0.13.1" } }` |
| `pipx` | Python CLI tools, isolated environments | `organize = { pipx = "organize-tool" }` |
| `uv` | Python packages via `uv tool` | `organize = { uv = "organize-tool" }` |
| `npm` | Global npm packages; optional exact `version`, verified from `npm ls --json`. A plain package without `version` pins the registry's latest package version in `depengine.lock` (dependency graph remains unpinned). Installs pass `--allow-scripts` for the requested package only, so npm 12 runs its install-time scripts; a user-level `ignore-scripts` or stricter allowlist still wins. | `typescript = { npm = { pkg = "typescript", version = "5.9.2" } }` |
| `pnpm` | Global pnpm packages; optional exact `version`, verified from `pnpm ls --json`. A plain package without `version` pins the registry's latest package version in `depengine.lock` (dependency graph remains unpinned). | `prettier = { pnpm = "prettier" }` |
| `bun` | Global bun packages | `tsx = { bun = "tsx" }` |
| `gem` | Ruby gems | `sass = { gem = "sass" }` |
| `yarn` | Global Yarn Classic packages; optional exact `version`, verified from `yarn global list`. A plain package without `version` pins the registry's latest package version in `depengine.lock` (dependency graph remains unpinned). | `typescript = { yarn = "typescript" }` |
| `yarn-berry` | Yarn Berry (v2+) global packages | `typescript = { yarn-berry = "typescript" }` |
| `composer` | Global PHP Composer packages | `php-cs-fixer = { composer = "friendsofphp/php-cs-fixer" }` |
| `apm` | Atom package manager (legacy) | `atom-beautify = { apm = "atom-beautify" }` |
| `vscode` | VS Code extensions | `golang = { vscode = "golang.go" }` |
| `vscodium` | VSCodium extensions | `golang = { vscodium = "golang.go" }` |
| `flatpak` | Flatpak apps; optional `remote`, `branch`, and `scope` (`user` or `system`) | `spotify = { flatpak = { pkg = "com.spotify.Client", remote = "flathub", branch = "stable", scope = "user" } }` |
| `snap` | Snap packages; risk shorthand or structured `track`/`risk`/`branch` | `hello = { snap = { pkg = "hello", track = "2.0", risk = "stable" } }` |
| `cask` | macOS Homebrew casks | `docker = { cask = "docker" }` |
| `mas` | Mac App Store, by numeric app ID or bundle ID | `xcode = { mas = "com.apple.dt.Xcode" }` |
| `appman` | AppImage packages via "AM"/"AppMan" (ivan-hc/AM) | `obsidian = { appman = "obsidian" }` |
| `container` | Container images via `docker`/`podman pull`; `tag` or immutable `digest`, optional OCI `platform` | `redis = { container = { manager = "podman", source = "redis", platform = "linux/amd64" } }` |
| `appimage` | Portable `.AppImage` binaries, installed under a stable name | `obsidian = { appimage = { url = "https://…/Obsidian-{latest}.AppImage" } }` |
| `android` | Download a `.apk` and hand it to Termux's package installer | `obsidian = { android = { url = "https://…/obsidian-{latest}-android.apk" }, when = { is_android = true } }` |
| `msi` | Install/remove a Windows Installer product by exact registry identity | `nvim = { msi = { repo = "neovim/neovim", asset = "nvim-win64.msi", product_name = "Neovim" } }` |
| `exe` | Install/remove a tokenized executable installer by exact Add/Remove Programs identity | `demo = { exe = { url = "https://…/demo.exe", product_name = "Demo", publisher = "Example", install_args = ["/quiet"], uninstall_exe = "C:\\Program Files\\Demo\\uninstall.exe", uninstall_args = ["/quiet"] } }` |
| `msix` | Install/remove a signed per-user MSIX package by exact package name and publisher | `demo = { msix = { url = "https://…/demo.msix", pkg = "Example.Demo", publisher = "CN=Example" } }` |
| `appx` | Install/remove a signed per-user AppX package by exact package name and publisher | `demo = { appx = { url = "https://…/demo.appx", pkg = "Example.Demo", publisher = "CN=Example" } }` |
| `macpkg` | Install a signed macOS Installer package by receipt `package_id`; removal is manual | `nvim = { macpkg = { url = "https://…/nvim.pkg", package_id = "com.neovim.Nvim" } }` |
| `dmg` | Install one declared `.app` bundle from a read-only disk image into the scope Applications directory; removal targets exactly that bundle | `nvim = { dmg = { url = "https://…/nvim.dmg", app = "Neovim.app", scope = "user" } }` |
| `sdkman` | SDKMAN! JVM SDKs | `java17 = { sdkman = "java" }` |
| `pacstall` | Pacstall packages (Debian-based AUR-like) | `neofetch = { pacstall = "neofetch" }` |
| `aur` | Arch User Repository (via configured `aur_helper`) | `google-chrome = { aur = "google-chrome" }` |
| `winget` | Windows Package Manager; typed `version`, `source`, `scope`, `architecture`, and `installer_type` | `git = { winget = { pkg = "Git.Git", version = "2.53.0", source = "winget", scope = "machine" } }` |
| `scoop` | Windows via Scoop; optional exact `version`, `bucket`, `scope` (`user` or `global`), and architecture (`32bit`, `64bit`, `arm64`) | `git = { scoop = { pkg = "git", bucket = "main", version = "2.53.0.2" } }` |
| `choco` | Windows, via Chocolatey; exact `version`, `prerelease`, typed `source`, and `architecture` | `firefox = { choco = { pkg = "firefox", version = "128.0.0", source = "https://community.chocolatey.org/api/v2/" } }` |
| `conda` | Conda packages; deterministic `environment`/`prefix`, exact `version`/`build`, ordered `channels` | `numpy = { conda = { pkg = "numpy", environment = "data", version = "2.1.0", channels = ["conda-forge"] } }` |
| `asdf` | asdf plugins; optional mise `backend` selects aqua, cargo, github, go, npm, or pipx (requires mise); optional `version` requests an exact tool version. mise installs do not activate globally (`mise use -g` is not called). A version is not an artifact/registry lock pin | `nodejs = { asdf = "nodejs" }`; `oh-my-pi = { asdf = { pkg = "can1357/oh-my-pi", backend = "github", version = "1.2.3" } }` |
| `nix` | Nix user-profile packages via `nix profile`; `pkg` is the flake attribute, optional `source` flake reference (default `nixpkgs`) | `ripgrep = { nix = { pkg = "ripgrep", source = "nixpkgs" } }` |
| `git` | Clone + build (see field table above) | `ctpv = { git = { url = "...", build = "make install" } }` |
| `local` | Install a project-vendored raw file or stdlib-supported archive without network access | `mytool = { local = { local_path = "vendor/mytool", checksum = "sha256:..." } }` |
| `github` | Recommended for GitHub Releases; matches an asset *pattern* against the real asset list (see above) | `yq = { github = { repo = "mikefarah/yq", asset = "yq_{os_any}_{arch_any}" } }` |
| `http` | Download + extract + checksum (see field table above) | `fastfetch = { http = { url = "...", checksum = "sha256:auto" } }` |
| `deb` | Download a Debian package and track its exact dpkg package identity for observe/remove | `delta = { deb = { url = "https://example.test/git-delta_0.20.1_amd64.deb", pkg = "git-delta" } }` |

Conda channels are searched in declaration order; they do not prove the
origin of an installed package. Older v2 locks that recorded the first channel
as the package source cannot be used safely. Regenerate those locks with a
whole-schema `depengine update` before installing.

`rustup` manages whole toolchains, so its managed identity is the declared
selector rather than a crate or binary name: observation matches only that
selector (a dated nightly never satisfies a bare `nightly`), and removal
uninstalls exactly that toolchain. Channels are mutable, so `stable` is not a
lockable identity; pin the toolchain with an exact release selector when the
build must not move. `profile` only affects the install invocation, and
component/target drift is not observed yet, so declaring a toolchain is not a
claim that its components match. A distro `rust` package and a rustup-managed
toolchain can coexist in separate roots; depengine does not treat them as the
same owned resource.

### Ecosystem desired-state coverage

Ecosystem methods do not all expose the same controls. Exact version intent is
supported by WinGet, Scoop, Chocolatey, Cargo, Go, pipx, uv, pip, npm, pnpm,
Bun, RubyGems, Yarn Classic, Composer, SDKMAN, Conda, and asdf/mise. Their
installed-version checks read the selected package manager's installed
metadata or the manager's version-specific install target. Exact checks require
the requested version, while observations retain a different installed version
so status/reconciliation reports version drift rather than absence. For pip,
pipx, uv, RubyGems, Composer, npm, pnpm, Bun, and Yarn Classic, versionless
observations also use installed-version queries: a failed command or incomplete
capture cannot prove absence, and a trustworthy version is reported when found.
Only recognized not-installed responses or complete inventories without the
requested package establish absence.
RubyGems
can keep multiple versions installed, so its observation selects the requested
version when it appears anywhere in the installed version list. asdf/mise and
SDKMAN likewise distinguish an installed-but-different version from a missing
tool. For asdf/mise, observation checks both available managers and selects the
requested exact version if either reports it; a failed query cannot establish
absence or drift without positive evidence. Removal queries the inventories
again and uninstalls only when the requested version has one verified backend
owner. With no exact version, exactly one installed version across both managers
is required; missing, duplicated, or ambiguous ownership requires manual
resolution instead of guessing which manager to modify.
Source or registry selection is available where the adapter has a typed field.

These methods are not yet universally lockable to immutable package identities.
Authenticated registries must use the package manager's authentication
mechanism rather than credentials embedded in URLs.

---

## Hooks & dependencies

### Pre-install hooks (selected candidate transition)

```toml
[tools.myenv]
pre_install = { run = ["myenv-prereq", "--check"] }

  [tools.myenv.native]
  pkg = "my-env"
```

A tool-level `pre_install` is a generic hook: it is projected onto whichever
candidate is actually selected. It runs only when that candidate requires a
real install/upgrade transition; an already-satisfied or unavailable candidate
does not consume the hook. If it fails, the transition stops. Hooks require
`--allow-arbitrary-code`.

Hooks are transition callbacks, not managed installation methods. Running an
upstream installer such as `curl ... | sh` or `irm ... | iex` from a hook does
not tell depengine which files the script installed, how to observe them, or
how to remove or roll them back. Likewise, `http` and `github` methods download
artifacts but never execute them; an installer-script URL is rejected during
validation instead of installing the script text as the tool payload. For a
tool distributed this way, declare a supported native package or the underlying
managed HTTP/GitHub binary or archive with explicit paths and checksum
verification where available. See [Support boundaries](support-boundary.md).

When a hook belongs to one install method, put it inside that method table. It
then cannot leak to a fallback candidate:

```toml
[tools.myenv.native]
pkg = "my-env"
pre_install = { run = ["native-helper", "prepare"] }

[tools.myenv.github]
repo = "example/myenv"
asset = "myenv_{os_any}_{arch_any}.tar.gz"
```

If the native candidate is unavailable and the GitHub candidate wins,
`native-helper prepare` is not run. Method-local `post_install` has the same
ownership rule. Tool-level and method-local hooks on the selected candidate run
in declaration scope order (generic tool hook, then candidate hook) for the
matching before/after transition.

The string form is a POSIX shorthand and executes as `sh -c <command>`. For
portable or shell-independent hooks, declare the executable and arguments
explicitly with `run`:

```toml
pre_install = { run = ["curl", "-fsSLo", "tool.zip", "https://example.com/tool.zip"] }
```

`run` never inserts a shell or interprets pipes, redirects, globbing, or
variable expansion. Invoke the desired interpreter explicitly when those
features are required. A list can provide platform-specific variants or
multiple sequential steps:

```toml
pre_install = [
  { run = ["sh", "-c", "curl -fsSL \"$URL\" | tar -xz"], when = { target_family = ["unix"] } },
  { run = ["pwsh.exe", "-NoProfile", "-NonInteractive", "-Command", "Invoke-WebRequest $env:URL -OutFile tool.zip"], when = { target_family = ["windows"] } },
]
```

The shell-command form `{ cmd = "...", when = {...} }` explicitly means
`sh -c`; it is a current schema form, not a version-compatibility parser. Prefer
`run` because it preserves argv boundaries. PowerShell (`pwsh.exe`),
Windows PowerShell (`powershell.exe`), `cmd.exe`, Nushell, or any other
interpreter can be selected explicitly through `run`.

### Tool-to-tool dependency

```toml
zathura-pdf-mupdf = { requires = ["zathura"], pacman = "zathura-pdf-mupdf" }
```
A dependency can be gated per-platform with `requires_when`: useful when a
dep is only needed for some `when`-gated methods:

```toml
requires      = ["unzip", "fontconfig"]
requires_when = { fontconfig = { target_family = ["unix"] } }
```

`fontconfig` participates in the install graph only on unix; on Windows the
edge disappears (no dangling-ref error, no blocking).

#### Optional dependencies

Use `optional_requires` to declare tool-level requirements that are disabled
unless selected by the operator. A shared schema can declare the same tools on
all machines; each machine chooses the additional requirements to install:

```toml
schema_version = 1

[defaults]
optional_dependencies = ["ripgrep"]

[tools.editor]
requires = ["git"]
optional_requires = ["ripgrep", "fd"]

[tools.git]
native = true

[tools.ripgrep]
dependency_only = true
native = true

[tools.fd]
dependency_only = true
native = true
```

In this example `editor` is a virtual group. Installing it installs `git`
and `ripgrep`, but not `fd`. Optional targets declared locally should use
`dependency_only = true` if they must not also be normal installation roots.
An independent root is still installed normally; optional selection controls
edges, not whether an independently selected tool is installed. Catalog-only
optional targets are resolved as dependency-only tools when enabled.

- Selection precedence is CLI > personal manifest > project defaults > none.
  An explicit empty list `[]` disables all optional edges; `["*"]` selects all,
  including transitive optional requirements. A manifest containing `schema_version = 1` and
  `[defaults]` is sufficient; `[packages]` may be omitted. Selection is global by tool name; unused names in
  a reusable manifest are ignored. Explicit CLI names not found in the resolved
  declarations are errors. Names are unique and literal; `*` is reserved for
  selecting all, not a dependency name.
- The project schema still wins over the manifest and catalog for tool
  declarations and ordinary defaults. Each explicit `optional_requires` list
  replaces the lower-layer list; an empty list clears it. Selection is the
  sole precedence exception and runs after layering, including during catalog
  expansion. The CLI replaces (rather than extends) the inherited selection.
- A name appearing in `requires` is mandatory regardless of optional selection.
  `requires_when` can gate both mandatory and optional requirements. The
  declared graph represents selected optional edges before host gating;
  effective graph views apply the usual platform conditions.
- Disabled optional edges are not traversed, do not require a local declaration
  or catalog recipe, and do not participate in cycle detection or lock coverage.
  Enabled edges are normal requirements: missing dependencies and cycles fail
  validation, dependencies run first, and failures block dependents. A selected
  dependency also pulls in its own mandatory and selected optional requirements.
- This is explicit opt-in, **not best-effort installation**. `--only`,
  `--profile`, and `--skip` retain their existing root-selection behavior; an
  enabled requirement cannot be skipped merely by excluding it as a root.
  `--only` can still request a declared dependency-only tool independently.
- Run `depengine update` with the same selection after enabling an extra not
  covered by the current lockfile. Keep separate lockfiles for different
  selections if sharing locks between machines, using `--lock` on `update`,
  `install`, `upgrade`, `status`, `doctor`, and `audit`. The default lock path
  remains schema-derived. The lock format is unchanged; updating the same path
  with a different selection can remove coverage for disabled extras.
  Disabling an extra does not automatically uninstall it. Selection changes
  alone do not mark the owner tool outdated: desired-state fingerprints exclude
  optional edges, while the full definition fingerprint includes active edges.
- Optional requirements are tool-level only, including manifest packages and
  catalog recipes. Candidate prerequisites continue to use method `requires`.
  Use `depengine graph --only editor` to inspect the selected closure and
  `depengine why editor --fields` for declaration provenance.

For a temporary override, every project command that merges the schema,
manifest and catalog accepts `--with-optional` (all),
`--with-optional=fd,ripgrep` (named subset), or `--without-optional` (none).
The two flags cannot be combined. For persistent preferences, put the list in
the local manifest. For example, to keep desktop and server pins independent:

```sh
depengine update --with-optional --lock desktop.lock
depengine install --with-optional --lock desktop.lock --frozen-lockfile
depengine update --without-optional --lock server.lock
depengine install --without-optional --lock server.lock --frozen-lockfile
```

For example, to opt into only `bat` and `fzf` for a shell that declares
`optional_requires = ["bat", "lsd", "memy", "fzf"]`, use
`depengine install --only zsh --with-optional=bat,fzf`. This selects those
optional edges for this invocation; it does not prevent `lsd` or `memy` from
being installed if they are independent roots. Declare them as
`dependency_only = true` if they should be installed only when selected as
dependencies or requested explicitly.

Candidate-only prerequisites are declared inside the method. They run lazily
only if that candidate is reached, and a failure discards that candidate while
allowing fallback:

```toml
[tools.software-properties-common]
dependency_only = true
apt = "software-properties-common"

[tools.nvim.ppa]
kind = "native"
pkg = "neovim"
requires = ["software-properties-common"]
sources = [{ kind = "apt-ppa", name = "ppa:neovim-ppa/stable" }]
```

Supported source kinds are `apt-ppa`, `dnf-copr`, `scoop-bucket`, and
`brew-tap`. `url` is supported only for `scoop-bucket` and `brew-tap`;
`apt-ppa` and `dnf-copr` identify their repositories by `name`.

Explicit `scoop-bucket`/`brew-tap` URLs are repository identity, not an
unverified add hint. If a bucket/tap with the declared name already exists,
depengine checks that its configured origin matches the declared URL and fails
that candidate on a mismatch instead of installing from the other origin.
Source URLs must be credential-free and cannot contain query strings or
fragments; use `secret_ref` for supported authentication instead. The exact
credential-free URL is retained in the source-preparation journal so crash
recovery performs the same origin check rather than falling back to a name-only
probe.

A `brew-tap` or `scoop-bucket` may also declare
`revision = "<full-git-object-id>"` alongside an explicit `url`. The value must
be a full lowercase 40- or 64-character Git object ID. Before the source is
used, depengine checks its local repository `HEAD` against that ID using
read-only Git inspection; a newly added source is checked before preparation
can complete and is removed on mismatch. This does not fetch, checkout, or
reset the source. Homebrew may still auto-update a verified tap during package
installation; Scoop package installation uses the verified local bucket.

For example:

```toml
[[tools.example.sources]]
kind = "brew-tap"
name = "corp/tools"
url = "https://github.com/corp/homebrew-tools.git"
revision = "0123456789abcdef0123456789abcdef01234567"
```

For a Git-backed `scoop-bucket` or `brew-tap` with an explicit, credential-free
HTTPS `url`, use `secret_ref = { provider = "env", name = "CORP_TOKEN" }` to
provide an HTTP Bearer token. The value is read only when that candidate needs
to add the source, and is passed to Git in that child process's environment.
The token stays in that child process's environment. The schema, plan, lock,
state, command arguments, and logs contain no token value.
Missing, empty, or unsupported secrets fail that candidate and allow the next
method to be tried. Authentication for `apt-ppa` and `dnf-copr` is rejected
during schema validation; source roles other than host configuration are
rejected during planning. The token is not installed as a persistent Git
credential; later source updates need their own
host credential setup. Sources are checked before mutation. `depengine.lock`
stores a hash of each candidate's host-source `kind`/`name`/`url` declaration
and any declared Brew/Scoop `revision`; `--frozen-lockfile` requires that
identity to exist and match, while `depengine update` is the operation that
accepts a changed declaration. The declaration hash is not a general lock on
repository contents or a trust root; only a separately declared Brew/Scoop
revision is checked against local source `HEAD`, with the Homebrew auto-update
limitation described above. `dependency_only`
tools are not normal roots, but remain selectable with `--only`.

### Virtual tools: dependency groups with no methods

A tool may contain only `requires`, with no install methods:

```toml
[tools.devenv]
requires = ["zsh", "tmux", "fzf"]
```

Such a tool is a dependency group. Installing it installs its requirements and
then reports the group as virtual; it does not invent or execute an install
candidate of its own.

`post_install` accepts the same string, table, and list forms, including
per-command `when` conditions. It may be declared at tool level (generic to the
selected candidate) or inside one method table (candidate-local):

```toml
post_install = { run = ["fc-cache", "-fv"], when = { target_family = ["unix"] } }
```

The plain-string form stays valid and is unconditional.

---

## Platform targeting

### Complex case: multiple methods + distro condition

```toml
[tools.DepartureMono]
post_install = { cmd = "fc-cache -fv", when = { target_family = ["unix"] } }

  [tools.DepartureMono.aur]
  pkg  = "otf-departure-mono-nerd"
  when = { distro_family = ["arch"] }

  [tools.DepartureMono.scoop]
  pkg  = "nerd-fonts/DepartureMono-NF"
  when = { target_family = ["windows"] }

  [tools.DepartureMono.http]
  url        = "https://github.com/ryanoasis/nerd-fonts/releases/download/{latest}/DepartureMono.zip"
  extract_to = "~/.local/share/fonts/DepartureMono"
  when       = { target_family = ["unix"] }
```

> **Field ownership:** `requires`, `pre_install`, and `post_install` may be
> declared at tool level when they apply generically, or inside a method block
> when they belong only to that candidate. Method-specific fields such as
> `kind`, `when`, `sources`, `url`, `build`, `checksum`, `extract_to`, `pkg`,
> and `git` stay inside the method block.

### Platform conditions (`when`), multi-dimension gating

A method's `when` clause can specify **multiple platform dimensions**. The
engine evaluates all non-empty fields against the detected system facts:

- **AND between fields**: when `arch` + `libc` + `os` are specified, all three
  must match.
- **OR within a field**: `arch = ["x86_64", "aarch64"]` is satisfied by
  either.
- **Empty fields are ignored**: a condition with only `arch` set doesn't
  require libc matching.
- **Nil / absent `when` always matches.**
- **`distro_family`** is the resolved *clan* (e.g. Ubuntu → `debian`), not
  the raw distro ID: use `distro_id` for exact-distro matching.

| Field | Type | Comparison | Example values |
|-------|------|------------|-----------------|
| `distro_family` | `string[]` | Exact (case-insensitive) | `arch`, `debian`, `fedora`, `alpine`, `openwrt`, `gentoo`, `macos`, `freebsd`... |
| `distro_family_not` | `string[]` | Excludes resolved clans; unknown does not match | `openwrt`, `opkg`, `fedora`... |
| `distro_id` | `string[]` | Exact (case-insensitive) | `ubuntu`, `arch`, `fedora`, `debian`, `alpine`... |
| `distro_version` | `string[]` | Exact normalized version | `22.04`, `24.04`, `14.6.1` |
| `distro_version_min` | `string` | Inclusive minimum | `22.04` |
| `distro_version_max` | `string` | Inclusive maximum | `24.04` |
| `arch` | `string[]` | Exact (case-insensitive) | `x86_64`, `aarch64`, `armv7l`... |
| `os` | `string[]` | Exact (case-insensitive) | `linux`, `darwin`, `windows`, `freebsd`, `openbsd`, `netbsd` |
| `target_family` | `string[]` | Exact (case-insensitive) | `unix` (linux, darwin, BSDs, termux), `windows` |
| `kernel` | `string[]` | Exact (case-insensitive) | `6.7.0-arch`, `5.15.0-generic`... |
| `kernel_min` | `string` | Inclusive minimum | `6.6` |
| `kernel_max` | `string` | Inclusive maximum | `6.8` |
| `libc` | `string[]` | Family-token prefix, trimmed and case-insensitive | `glibc` matches `glibc`; `musl` for Alpine. Detection emits no version, so `glibc 2.35` never matches. |
| `init_system` | `string[]` | Exact (case-insensitive) | `systemd`, `openrc`, `runit`, `sysvinit` |
| `is_wsl` | `bool` | Three-state | `true` needs a positive detection; `false` needs a conclusive negative; an inconclusive probe matches neither |
| `is_container` | `bool` | Three-state | Same rule as `is_wsl` |
| `is_android` | `bool` | Exact boolean | Uses Termux environment markers or Android build properties. Use this field instead of `os = ["android"]`: Termux reports `os = "linux"`. |

OpenWrt 25.12 and later resolve to the `openwrt` clan, whose native manager is
`apk`; 24.10 and older resolve to the legacy `opkg` clan. A `distro_family`
condition may name either `openwrt` or `opkg` and matches both, because they
describe the same distribution lineage.
`distro_family_not` excludes the listed clans using the same OpenWrt/opkg
aliasing. If the clan cannot be determined, this condition does not match.
As with any `requires_when` condition, a non-match disables that dependency
edge; it does not report an error.


Version conditions compare numeric and textual runs rather than applying SemVer
rules, because OS release identifiers are not uniformly SemVer. Numeric runs
ignore leading zeroes (`24.04` equals `24.4`); minimum and maximum bounds are
inclusive. A host with no detected distro version does not satisfy a version
condition.

`kernel` is exact and is not a range: `kernel = ["6.7"]` does not match
`6.7.0-arch1-1`. Use `kernel_min`/`kernel_max` for an inclusive range. Wildcard
or comparison-operator syntax in `kernel` or `distro_version` is reported by
`depengine validate` as `W_AMBIGUOUS_CONDITION`, as is a libc value that carries
a version or an inverted min/max pair.

`is_wsl` and `is_container` are three-state. A positive detection sets the fact
to `true`; a conclusive probe that found nothing sets it to `false`; a probe
that could not run leaves it unknown. `true` matches only a positive detection,
`false` matches only a conclusive negative, and unknown matches neither. This is
fail-closed: an unreadable `/proc/version` or cgroup file is not silently
treated as "not WSL" or "not a container". The `{is_wsl}` and `{is_container}`
placeholders expand to `true`, `false`, or `unknown`. The full detection and
matching contract is in
[the environment conditions spec](specs/environment-conditions.md).

```toml
# AUR only on Arch, HTTP fallback everywhere else
[tools.DepartureMono]
  [tools.DepartureMono.aur]
  pkg  = "otf-departure-mono-nerd"
  when = { distro_family = ["arch"] }

  [tools.DepartureMono.http]
  url = "https://github.com/ryanoasis/nerd-fonts/releases/download/{latest}/DepartureMono.zip"
```

```toml
# Different binary per architecture + libc combination
[tools.restic]
  [tools.restic.http]
  url  = "https://github.com/restic/restic/releases/download/{latest}/restic_{latest}_linux_{arch}.bz2"
  when = { arch = ["x86_64", "aarch64"], os = ["linux"], libc = ["glibc"] }

  [tools.restic.http-musl]
  kind = "http"
  url  = "https://github.com/restic/restic/releases/download/{latest}/restic_{latest}_linux_{arch}_musl.bz2"
  when = { arch = ["x86_64", "aarch64"], os = ["linux"], libc = ["musl"] }
```

```toml
# WSL-specific install
[tools.podman]
  [tools.podman.native]
  when = { is_wsl = false }

  [tools.podman.http]
  url  = "https://github.com/containers/podman/releases/download/{latest}/podman-wsl-{arch}.zip"
  when = { is_wsl = true }
```

```toml
# Termux-specific asset: `os = ["android"]` won't match here, use is_android.
# The .apk filename is a direct function of the release tag (there is no "v"
# prefix mismatch; see the {version} caveat under the Android method above), so
# a plain `url` with {latest} is enough; no `github` candidate needed.
[tools.obsidian]
  [tools.obsidian.android]
  url  = "https://github.com/obsidianmd/obsidian-releases/releases/download/{latest}/obsidian-{latest}-android.apk"
  when = { is_android = true }

  [tools.obsidian.gh_linux]
  kind = "github"
  repo = "obsidianmd/obsidian-releases"
  asset = "Obsidian-{version}.AppImage"
  when = { os = ["linux"] }
```

```toml
# Rolling/unstable build published as a release tagged like the branch
[tools.somefork]
  [tools.somefork.gh_unstable]
  kind   = "github"
  repo   = "someorg/somefork"
  branch = "unstable"   # literal tag name, no ambiguity with "use releases"
  asset  = "somefork-linux-{arch_any}"
```

```toml
# Kernel-specific DKMS package. Use an inclusive range, not a list of exact
# `uname -r` values: exact equality would stop matching after a kernel update.
[tools.v4l2loopback]
  [tools.v4l2loopback.aur]
  pkg  = "v4l2loopback-dkms"
  when = { distro_family = ["arch"], kernel_min = "6.7", kernel_max = "6.99" }
```

> Run `depengine why <tool>` to inspect which method applies on the
> current machine and why the others were skipped. Inferred native fallback
> candidates are identified explicitly, and candidates excluded by `method_only`
> are reported as policy exclusions rather than as unavailable methods.
>
> **Native fallback rule:** shorthand scalar/bool declarations are convenience
> syntax and implicitly include a native fallback. For example,
> `fzf = { go = "github.com/junegunn/fzf" }` yields `native` + `go` candidates.
> An explicit method table means exactly what it declares: `[tools.fzf.go]` does
> **not** inject a hidden native candidate. Declare `native` explicitly when a
> full-table tool should retain native fallback. Native-manager shorthand such
> as `apt = "fd-find"` or `brew = "ripgrep"` is itself explicit native intent.

---

## Per-tool method control

`[defaults].method_prefer` and tool-level `method_prefer` are priority prefixes:
unlisted methods remain available as fallbacks. The older
`[defaults].method_order` name is still accepted as a compatibility alias; do
not set both. Use `method_only` when fallback must be disabled.

Override the preference for a single tool with `method_prefer` (prefix) or
`method_only` (exclusive list):

```toml
# Try cargo first, fall back to the default order:
myapp = { method_prefer = ["cargo"], cargo = true }

# Only use these methods, in this order: no fallback:
legacy = { method_only = ["aur", "git"], aur = { pkg = "legacy" }, git = { url = "..." } }
```

- **`method_prefer`** prepends the listed methods before the global
  `method_prefer`; methods not listed are still tried as fallbacks.
- **`method_only`** restricts the tool to exactly these methods, in this
  order: the global `method_prefer` is ignored for this tool.
- Both live at tool level (same level as `requires`, `tags`, `post_install`),
  not inside a method block.

### Tool-wide exact version (opt-in)

A `version` declared **on the tool** requires all eligible installation
methods to honor that same concrete version. A method that cannot represent
an exact version is skipped as `skip_capability` by `why` and execution. The
schema is invalid if none of the selected methods can honor the requirement,
or if any method declares a conflicting local version. For example:

```toml
[tools.typescript]
version = "5.9.2"
method_only = ["native", "npm", "pnpm"]
native = "typescript"
npm = "typescript"
pnpm = "typescript"
```

Here `native` cannot guarantee an exact package version and is skipped;
`npm` and `pnpm` can receive `5.9.2` as their version request. An exact
version must be an explicit, immutable selector, not `latest`, `stable`,
`1.x`, or a range. **This is an eligibility and verification obligation,
not a promise that every registry publishes the same version.** Adapters
with extra source restrictions remain constrained by their own contract
(e.g. `cargo.git` is not an exact crate version, while HTTP requires a
supported `go-json` release source and a complete `major.minor.patch`).

**Compatibility:** versions declared only **inside a method** are still
local to that method; they do not silently become a tool-wide requirement.
Adding a tool-wide version changes desired-state identity, but it does not
migrate existing installations or change managers automatically. Existing
tracked-method and unknown-effect protections still apply. The new field
is a narrowly scoped correctness contract; it does not add generic version
pinning to native package managers.

**Tracked installations and preference changes.** `method_prefer` and
`method_only` control which *eligible* candidate is tried first; changing them
does not authorize migration or coexistence with a different recorded method.
When `install` encounters a usable method or differently labeled candidate
that conflicts with the stored installation identity, it stops before adding
sources, running lifecycle hooks/prerequisites, or invoking an installer.
`depengine why <tool>` reports `tracked_method_conflict`; `install --dry-run`
respects the same boundary. Methods known to be unavailable may still fall
through to a matching tracked method. The original installation and state are
preserved. To change managers, first inspect and explicitly remove the tracked
installation with `depengine remove <tool>` while its method is still declared,
then change the preference and reinstall. If the installation was removed
externally, inspect the host and use `depengine forget <tool>` to release the
tracking record; **forget does not remove software**. Coexistence and automatic
cross-manager migrations are not supported by this safety boundary.
When the tracked method comes from a personal manifest, use
`depengine remove <tool> --schema <schema> --manifest <manifest>` to include
that manifest in removal validation.

**Shared declared package targets.** A second logical tool that declares the
same method kind and package specifier as an existing tracked installation is a
possible alias of the same physical package. `install` reports
`shared_declared_target` and refuses to install, upgrade or replace that
package, and `depengine why` returns the same class instead of presenting the
candidate as runnable. An already-satisfied target is still reported as
installed because it requires no host mutation. This guard compares declared
kind and package strings only: cross-manager aliases, alternate package names,
PATH or executable collisions, and records without package metadata remain
unproven, not disjoint. Separate `XDG_STATE_HOME` roots are outside this guard
entirely; use one canonical state root for schemas sharing a physical manager
namespace.

Two tools in the **same schema** that declare the same package are not rejected
up front. The first installation becomes the managed owner; the second observes
the package this run installed and is recorded as `observed_only`, never as a
second owner (`TestSameRunDuplicatePackageYieldsSingleManagedOwner`). Removing
the managed owner is then blocked by the shared-package guard until the duplicate
record is resolved.

`kind` selects the adapter. A candidate subtable name selects that same kind
only when it is a known method name; otherwise it is a label and the subtable
must set `kind` explicitly. Order selectors match either a kind or an exact
candidate label. TOML declaration order is never an order control, and
`[defaults].method_prefer` plus per-tool `method_prefer` are prefixes: unlisted default
methods remain available. Only `method_only` removes the remainder.

Selectors are literal. Host placeholders such as `{distro_family}` are rejected
before expansion because they would make candidate order, v1 pin keys, and
`MethodsHash` depend on the parsing host. Express per-host selection with
`when` conditions on candidates and keep the order list stable across hosts.

---

## Placeholders

Placeholders are `{name}` tokens. Platform-fact placeholders are expanded in
string fields before installation; adapter-owned placeholders are interpreted
later by the adapter that owns their field.
Native `{arch}` and `{os}` facts expand in every eligible method-config string,
including `repo` + `asset` methods and their paths or nested configuration.
GitHub's `{arch_any}` and `{os_any}` tokens remain intact for asset matching.

- **Unknown name**: a typo like `{archh}` isn't in the table below, so it's
  left untouched by `Expand` and flagged as `W_UNKNOWN_PLACEHOLDER`. This
  also catches typos outside the `{lowercase_snake_case}` charset, such as
  `{Arch}`, `{ARCH}`, or `{arch-name}`: placeholder names are matched
  case-sensitively, so any of those are "unknown" even though `{arch}` is
  valid.
- **Wrong owner or field**: adapter-owned tokens only have meaning in the
  locations shown below. In particular, asset-matching tokens in a literal
  `url` are not generic substitutions and remain unresolved.

| Placeholder | Source | Valid for | Example |
|-------------|--------|-----------|---------|
| `{arch}` | Native host facts | any method | `x86_64`, `aarch64` |
| `{os}` | Native host facts | any method | `linux`, `darwin` |
| `{distro_family}` | Resolved clan | any method | `debian`, `arch`, `fedora` |
| `{id}` | Native host facts | any method | `ubuntu`, `arch` |
| `{distro_name}` | Native host facts | any method | `Ubuntu 24.04 LTS` |
| `{distro_version}` | Native host facts | any method | `24.04`, `14.6.1` |
| `{distro_id_like}` | Native host facts | any method | `debian` |
| `{target_family}` | Native host facts | any method | `unix`, `windows` |
| `{kernel}` | Native host facts | any method | `5.15.0` |
| `{libc}` | Native host facts | any method | `glibc`, `musl` |
| `{init_system}` | Native host facts | any method | `systemd`, `openrc` |
| `{detection}` | Native host facts | any method | `os-release` |
| `{confidence}` | Native host facts | any method | `high`, `medium` |
| `{is_wsl}` / `{is_container}` | Native host facts | any method | `true`, `false`, `unknown` |
| `{is_android}` | Native host facts | any method | `true`, `false` |
| `{pkg}` | Adapter-owned: substituted at install time | **`native` only** (or a manager name used directly as `kind`, e.g. `kind = "apt"`) | package name |
| `{latest}` | Adapter-owned: resolved via GitHub API | Literal `url` in `git`, `http`, `appimage`, `android`, or `msi` | `v1.2.3` |
| `{version}` | Adapter-owned: matched against a resolved GitHub release tag | `asset` in `github`, `http`, `appimage`, `android`, or `msi` when using `repo` + `asset` | matches `v1.2.3` or `1.2.3` |
| `{arch_any}` | Adapter-owned: matched (not substituted) against real asset names | Same `repo` + `asset` methods, `asset` field only | matches `x86_64`/`amd64`/`x64`, etc. |
| `{os_any}` | Adapter-owned: matched (not substituted) against real asset names | Same `repo` + `asset` methods, `asset` field only | matches `darwin`/`macos`/`osx`, etc. |

The native host-fact placeholders are expanded for every method kind.
The remaining tokens are field-specific: `{pkg}` belongs to native commands,
`{latest}` belongs to literal artifact URLs, and `{version}`/`{arch_any}`/
`{os_any}` belong only to GitHub release `asset` matching.

```toml
# {arch}/{os} expand from native host facts before installation:
fastfetch = { http = { url = "https://example.com/{os}/{arch}/fastfetch.deb" } }

# {latest} is resolved in a literal artifact URL via GitHub's API:
fastfetch = { http = { url = "https://github.com/fastfetch-cli/fastfetch/releases/download/{latest}/fastfetch-linux-amd64.deb" } }

# Matching placeholders belong to repo+asset, never a literal URL:
yq = { github = { repo = "mikefarah/yq", asset = "yq_{os_any}_{arch_any}" } }

# WRONG: {pkg} on an http method is never substituted: it ships as a
# literal "{pkg}" in the URL. {pkg} only works on a native method:
# broken:  sometool = { http = { url = "https://example.com/{pkg}.deb" } }
# correct: sometool = { apt = "sometool-bin" }  # native, {pkg} substituted internally
```

---

## Manifest merge rules

See [schema, manifest and catalog](catalog.md) for an overview of the layers.

`schema.toml` and `~/.config/depengine/manifest.toml` merge by field:

1. Most scalar/list fields: the schema wins when both files set a value.
2. Maps such as `pkg_overrides`: keys are combined; the schema wins on a
   duplicate key.
3. Sets such as `tags`: values are combined without duplicates.
4. `pre_install`, `post_install`, `requires`, `optional_requires`,
   `method_prefer`, and `method_only`: a schema value replaces the manifest value instead of
   merging with it.
5. Manifest-only tools are ignored unless the manifest sets
   `[manifest] allow_new_tools = true`.

An implicit platform condition added while parsing a method is a default, not an
unconditional constraint: an explicit user `when` on that candidate may
override it. During layer merge, the project-layer implicit guard is preserved
only on a higher-priority candidate with matching identity; it does not constrain
a distinct candidate. The merged configuration is independent of both inputs and
does not alias either input.

Run `depengine why <tool>` to see candidate status together with normalized
non-secret identity fields (for example version/revision, registry/source,
scope, environment/prefix, and architecture). Candidates that share a display
name are suffixed with their zero-based ordinal (`http #0`, `http #1`). `why`
warns only when same-kind candidates still lack durable unique identity: an
unlabeled candidate or a duplicated label. Multiple same-kind candidates with
unique labels are already unambiguous for upgrade, remove, and lock state. Add `--fields` to see exactly
which layer contributed each field for a given tool; `--json` exposes identity
metadata under `intent` plus `candidate`/`candidate_known` ordinals.

## Catalog recipes

A catalog is an optional layer of reusable recipes below the personal manifest.
User recipes live at `<catalog-root>/<name>.toml`; the file system is the index,
so a lookup never scans the directory. The binary also embeds a read-only
fallback for `golang`. The public Git checkout has an opt-in library under
[`recipes/`](../recipes/README.md), including `nvim`.
They use the same parser, declarative/integrity validator, canonical digest,
lock v2 identity and provenance as recipes on disk.

Default root:

- Linux/Unix: `$XDG_CONFIG_HOME/depengine/catalog`, falling back to
  `~/.config/depengine/catalog` when `XDG_CONFIG_HOME` is unset or relative.
- macOS: `~/Library/Application Support/depengine/catalog`.
- Windows: `%AppData%\depengine\catalog`.

`--catalog <dir>` (repeatable) and `DEPENGINE_CATALOG` (a path list) replace the
default **filesystem** roots; the embedded fallback remains last. `--no-catalog`
disables both filesystem and embedded recipes. The first filesystem root
containing a name wins; roots are not field-merged. A broken user recipe is an
error, never a reason to fall back to the embedded version. In `why --fields`,
embedded recipes show `root: builtin`, `root_index: -1` in JSON and a logical
`builtin:builtin_recipes/<name>.toml` path. `doctor` lists the embedded source
as `builtin (embedded, present)`.

The binary fallback remains deliberately small:

- `golang`: native aliases, Arch AUR, and Linux amd64 HTTP resolved from
  official Go release metadata with a concrete SHA-256. The HTTP version
  selector defaults to the latest stable Go release; other HTTP variants are
  not included until tested.

`recipes/depengine.toml.example` is a project-schema fragment, not a catalog
recipe. Catalog recipes reject command fields such as `build`, so a source
build cannot be imported or looked up from `recipes/*.toml`. The binary embeds
that self-update recipe and consumes it directly:

```sh
depengine self update          # rebuild from the embedded recipe and swap atomically
depengine self update --check  # exit 1 when the running revision is behind
```

`self update` resolves the recipe's source and the requested revision, then
clones, builds, verifies the new executable, and replaces the running binary
with a same-directory atomic rename. `{version}` in the recipe's build command
receives the resolved revision or tag. A failed clone or build leaves the
previous executable untouched. It refuses to replace a running executable on
Windows. `--ref` pins a branch, tag, or commit; `--bin-dir` selects the
destination; `--repo` overrides the recipe source; `--recipe <path>` loads a
different project-schema fragment with the same single `[tools.depengine]` git
method. The command does not write project state or a lockfile.

The Git-versioned library covers the portable method families: native, AUR,
Cargo, Go, npm/pnpm/Bun, pipx/uv, RubyGems, Composer, Flatpak, Snap, AppImage,
GitHub Releases and HTTP artifacts. `golang.toml` is also embedded; every other
recipe, including `nvim.toml`, is opt-in. Release-artifact recipes pin an
explicit release and a literal SHA-256. From a repository checkout use:

```sh
depengine import recipes/nvim.toml --dry-run
depengine import recipes/nvim.toml
# Alternatively choose the entire checkout directory explicitly:
depengine validate --catalog "$(pwd)/recipes"
```

A repository checkout is not automatically consulted. `import` reads a local
file and copies it to a user catalog; it does not fetch a remote URL or verify
publisher identity. Pin the Git revision and review the TOML before importing.
The optional `--expected-digest` verifies a separately trusted canonical
recipe digest. When `--catalog` points at a directory, it replaces the default
filesystem roots but still leaves embedded fallback last.

These shipped recipes can change in later binary versions. The lock v2 recipe
digest will detect changed content; run a whole-schema `depengine update`
when intentionally adopting the new recipe. A declaration with no matching
recipe still behaves as before.

For maintenance and publication, `depengine catalog audit --catalog <absolute-dir>`
independently checks every `*.toml` recipe in each selected filesystem root,
**including shadowed files**, without accessing the host's package managers or
remote sources. It reports invalid files and safety violations together, with
`--json` providing per-file canonical digests, candidates, warnings and errors;
it exits 2 on any failure. It audits filesystem recipes only, not the embedded
fallback (which is covered by project tests). No successful audit verifies
publisher identity, remote availability, or a checksum's provenance. See
[`recipes/CONTRIBUTING.md`](../recipes/CONTRIBUTING.md) for official and
independent community publication workflows.

A recipe uses the personal-manifest grammar with `recipe_version` instead of
`schema_version` and exactly one entry under `[packages]`:

```toml
recipe_version = 1

[packages.fd]
github = { repo = "sharkdp/fd", asset = "fd-v{version}-{arch}-unknown-linux-musl.tar.gz", checksum = "sha256:0000000000000000000000000000000000000000000000000000000000000000" }
```

The package name must match the file name (`fd.toml` declares `[packages.fd]`).
Names are ASCII and must match `[A-Za-z0-9][A-Za-z0-9._+-]{0,127}`; they may not
end with a dot or be a Windows reserved device name (`CON`, `PRN`, `COM1`, ...).
A recipe may not declare `[defaults]` or `[manifest]`, and lifecycle hooks,
command-typed fields, arbitrary-code plans and typed credential references are
rejected. Private credentials must be configured in an operator-controlled
project schema or personal manifest, never supplied by a shared catalog recipe.

`depengine import <recipe.toml>` applies that check before writing, and adds an
integrity floor: a candidate that downloads an artifact must declare
`checksum`. A `checksum_secret_ref` is not allowed in catalog recipes.
`checksum = "<algo>:auto"` is accepted but
warned as trust-on-first-use (TOFU) because the checksum is fetched with the
artifact. Import also inventories declared source selectors, package sources and
artifact/checksum/signature origins, including per-distribution sidecars. This
is not a complete inventory of runtime network requests or a verification of
publisher identity. The preview prints the canonical digest that lock v2 pins;
the recipe is written atomically as authored. Use `--expected-digest sha256:<hex>`
with a separately trusted canonical digest to reject changed recipe content.
Use `--dry-run` to preview without writing and `--force` to replace an existing
recipe with the same name.

The project schema then declares only its intent; the recipe supplies the
methods, sources and conditions the project did not override:

```toml
[tools.fd]
tags = ["cli"]          # project-specific; everything else comes from fd.toml
```

A field declared in the project schema wins over the recipe field by field. A
project-declared tool that resolves to no methods and no `requires` or
`optional_requires` is reported
by `depengine validate` as `W_INERT_TOOL`, with a hint to add a method, a
`requires`, or a recipe. An explicit `requires = []` is a deliberate marker for
a non-installable tool and does not warn.

Precedence is project schema, personal manifest, catalog roots in order, then
derived sources. The catalog is consulted only for tools declared by the project
schema and for their transitive requirement closure (including enabled
`optional_requires`). A tool admitted only by
`[manifest] allow_new_tools = true` is never resolved from the catalog. A
missing default root is not an error; an explicitly named root that is missing,
unreadable or not a directory is. Invalid TOML, an unreadable recipe, a symlink
recipe, or a file name that does not match the declared package name fails
closed.

Catalog content identity is pinned in lock v1 and v2 as a canonical digest of
the recipe document. Install fails closed when an existing lock has a missing
or changed digest for a catalog recipe, or a selected tool no longer comes
from its locked recipe. A non-frozen install without a lock does not persist a
project-lock digest. Use a
whole-schema `depengine update` to explicitly accept changes and write the v2
projection when coverage permits. Older clients do not understand a v1 lock
with `recipe_digest`; outside frozen mode they may proceed without the lock.
Do not use those clients with such a lock.
The digest covers the whole recipe, including fields that never reach the
resolved plan (`extract_to`, `link_dir`, `entrypoints`), and is computed before
host placeholders are expanded.

The pinned real-recipe corpus and its deterministic authoring tool live under
`testdata/recipe-corpus/dep-ixd-13/`. Run `go run ./scripts -write` to regenerate
the canonical projections and verify the source/license hashes; run
`go run ./scripts` to verify without writing. The corpus report records the
upstream revisions, projection metrics and sample limits. This tool is corpus
research tooling, not a general recipe import format or a change to project
schema behavior.

See [`design/adr-009-catalog-layout.md`](design/adr-009-catalog-layout.md) for
the full layout and lookup contract.
