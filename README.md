<h1 align="center">depengine</h1>

<p align="center">
  <b>Install the tools a project needs on whatever machine clones it —<br>
  and refuse to guess when the host is in an unknown state.</b>
</p>

<p align="center">
  <a href="https://github.com/Khorea1/depengine/actions"><img src="https://github.com/Khorea1/depengine/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--3.0--or--later-blue" alt="License"></a>
  <img src="https://img.shields.io/badge/go-1.27-blue" alt="Go 1.27">
</p>

depengine reads a `schema.toml`, chooses an install method that works on the
current machine, and falls back to the next configured method when one fails.
It can use native package managers, language package managers, GitHub releases,
direct downloads, Git builds, Flatpak, and other adapters.

It ships as one Go executable, with no separate depengine runtime. Linux has the
most coverage; macOS and Windows run the main test suite in CI, and Windows
supports winget, Scoop, Chocolatey, file locking, and state handling. See
[Platform notes](#platform-notes) for build and host-detection details.

New here? Jump to [Quick start](#quick-start).

```sh
depengine init --add "zsh,bat,nvim,ruff"
depengine validate
depengine install
depengine status
```

## Contents

- [Requirements](#requirements)
- [Installing depengine](#installing-depengine)
- [Shell completion](#shell-completion)
- [Quick start](#quick-start)
- [How depengine works](#how-depengine-works)
- [Schema, manifest, and catalog](#schema-manifest-and-catalog)
- [Common commands](#common-commands)
- [Install methods](#install-methods)
- [Lockfile and dry run](#lockfile-and-dry-run)
- [Offline artifact bundles](#offline-artifact-bundles)
- [Downloads and trust](#downloads-and-trust)
- [Editor support](#editor-support)
- [Platform notes](#platform-notes)
- [Environment variables](#environment-variables)
- [Troubleshooting](#troubleshooting)
- [Documentation](#documentation)
- [Development](#development)
- [Contributing](#contributing)
- [License](#license)

## Requirements

- **Go 1.27.1 or newer** to build from source, run the bootstrap script, or use
  `depengine self update`.
- **Git** for the bootstrap script, `self update`, and Git-based install methods.
- **Linux, macOS, or Windows.** Linux has the broadest native-manager coverage;
  the [platform notes](#platform-notes) describe the remaining limits.
- **Network access** for release downloads and package managers. Offline
  installs need a v2 lock and an artifact bundle.

The depengine binary itself has no runtime dependency on Go, Python, Node, or a
POSIX shell. Individual install methods still need their own package manager,
Git, or network access.

## Installing depengine

Pick the path that matches what you have:

- **Published release (recommended):** download the archive for your platform
  from [GitHub Releases](https://github.com/Khorea1/depengine/releases), verify
  the checksum, and put `depengine` on `PATH`.
- **Source bootstrap (Linux/macOS):** use the standalone script below when you
  have Git and Go but no depengine binary yet.
- **Build from a checkout:** run `go build -o depengine .` with the pinned Go
  toolchain.

Release tags also publish native package artifacts, a
`depengine_<version>_checksums.txt` file, and keyless cosign material. Verify
the downloaded archive against the checksum file before extracting:

```sh
# Linux: run from the directory containing the archive and checksum file.
sha256sum --check --ignore-missing depengine_<version>_checksums.txt
# macOS: use the same checksum file and `shasum -a 256 --check`.
```

The bootstrap path is intentionally separate because it needs Git and Go:

```sh
curl -fsSLo ./install-source.sh \
  https://raw.githubusercontent.com/Khorea1/depengine/master/scripts/install-source.sh
sh ./install-source.sh --bin-dir "$HOME/.local/bin"
# Optionally choose a specific tag or commit with --ref.
```

The script clones a temporary checkout, builds with that checkout's `go.mod`,
checks that the result starts, and stages the new executable before an atomic
rename. A failed clone or build leaves the current executable in place. The
bootstrap is not recorded in depengine state; use `depengine self update` for
later Unix upgrades. On Windows, replace the executable manually. Put the
destination on `PATH`, and avoid running unreviewed remote scripts as root.

`go install github.com/Khorea1/depengine@vX.Y.Z` is not supported. The main
module contains `replace` directives, and the Go tool rejects versioned
installs for modules that use them. Use a release artifact, the bootstrap
script, or a local checkout instead.

### Update depengine

After the first install, rebuild and replace the running executable from source
with:

```sh
depengine self update          # rebuild from upstream and swap atomically
depengine self update --check  # exit 1 when the running revision is behind
```

`self update` uses its own project-schema recipe. The binary embeds the recipe,
and [`recipes/depengine.toml.example`](recipes/depengine.toml.example) is the
public copy. The command resolves the source and revision, runs the recipe's
build command, checks that the new binary answers `version`, and then replaces
the running executable. A failed clone or build leaves the old executable
alone. It needs Git and Go, and it refuses to replace a running executable on
Windows.

Use `--ref` to pin a branch, tag, or commit; `--bin-dir` to choose the
destination; `--repo` to build from a fork; and `--recipe <path>` to load a
different single-tool Git recipe. It does not write project state or a
lockfile. Run `depengine update` afterwards if the project pins the binary.

When a project must track the binary, the same recipe works as a schema
fragment:

```toml
schema_version = 1

[tools.depengine]
method_only = ["git"]

[tools.depengine.git]
url = "https://github.com/Khorea1/depengine.git"
depth = 1
build = { run = ["go", "build", "-buildvcs=true", "-trimpath", "-o", "depengine", "."] }
artifact = "depengine"
extract_to = "~/.local/bin"
binary = "depengine"
```

The Git adapter verifies the installed revision from the clean Go build's VCS
stamp. Upgrading a tracked Git tool detaches the old target to a sibling
`.depengine-old` path, builds and verifies the replacement, and only then
removes the backup; a failed build or install restores the old target. Windows
keeps the ordinary remove-then-install behavior for tracked upgrades, and
`self update` refuses to replace a running executable there; use the release
artifact or the bootstrap script instead.

## Shell completion

`depengine completion <shell>` prints a completion script for `bash`, `zsh`,
`fish`, or `powershell`. Load it from your shell profile or the conventional
directory for that shell:

```sh
depengine completion bash > ~/.local/share/bash-completion/completions/depengine
depengine completion zsh > "${fpath[1]}/_depengine"
depengine completion fish > ~/.config/fish/completions/depengine.fish
```

```powershell
depengine completion powershell | Out-String | Invoke-Expression
```

Open a new shell after installing the script.

## Quick start

Create `schema.toml` in the project root. Start with one tool:

```toml
schema_version = 1

[tools]
simple = ["bat"]
```

`simple` declares a tool using its name as the native package name. If a
manager uses a different name, use an explicit override; [Add more tools](#add-more-tools)
shows one. Then validate, install, and check what depengine recorded:

```sh
depengine validate
depengine install
depengine status
```

`validate` exits 0 when the file is valid. `install` exits 0 on success, and
`status` lists the tools depengine recorded, so it is the quickest way to confirm
what happened.

Commit `schema.toml` with the project. Other contributors can run
`depengine install` after cloning and get the same declared tools, using the
methods available on their machine.

### Add more tools

Native package names often differ by distro, and some tools are easier to get
from a language package manager. Add those details to the same table:

```toml
[tools]
# Native package names may vary by package manager.
fd = { apt = "fd-find" }

# An ecosystem bucket expands to several compatible methods.
ruff = { python = true }
```

If an install fails, run `depengine doctor` first. It reports the host, the
configuration layers, and the available managers without changing anything.
The [troubleshooting guide](docs/troubleshooting.md) maps common messages to
fixes.

For conditions, hooks, dependencies, archives, GitHub assets, checksums, and
every supported method, see the [`schema.toml` reference](docs/schema-reference.md).

## How depengine works

depengine keeps parsing, ordering, and execution separate:

1. **Parse.** `internal/config` reads the project schema, personal manifest, and
   catalog recipe, then merges and validates them. It does not probe the host or
   run installers.
2. **Order.** `internal/graph` sorts tools by `requires` and rejects dependency
   cycles. The same dependency order drives installation planning and graph
   output.
3. **Execute.** `internal/exec` walks each tool's candidate methods in order,
   skips candidates whose conditions do not match, resolves the selected method
   to a concrete plan, and calls its adapter. A failed candidate falls back to
   the next one.

CLI code does not call package managers directly. Adapters do, through
`internal/run.Runner`; install state lives in `internal/state`, and lock data
lives in `internal/lock`. CLI workflows are in `internal/app`. For package
boundaries and the full execution flow, see [architecture](docs/architecture.md).

## Schema, manifest, and catalog

A project starts with `schema.toml`. Two optional layers can add or override
tools: a personal manifest for your machine, and a catalog of reusable recipes.
The binary embeds only one recipe, `golang`. The project-maintained library,
including Neovim, lives in the Git-versioned [`recipes/`](recipes/) directory
and requires an explicit import or `--catalog` selection. Independent catalogs
can use the same format, but no community registry exists. The collection is indexed in
[`recipes/README.md`](recipes/README.md) and covers every portable method
family without duplicate method entries.

```toml
schema_version = 1
[tools]
golang = {}
```

The Go recipe includes native/AUR candidates and a Linux amd64 archive with
a Go-release JSON version selector and publisher SHA-256, resolved to an exact
artifact before installation. Set `method_only = ["http"]` and override the
HTTP candidate `version` to request a particular Go release or stable line. The depengine executable is **not** a catalog recipe: catalog recipes
must stay declarative, and `import`/lookup reject command fields such as
`build`. Use [`depengine self update`](#installing-depengine), which consumes
its own embedded recipe (public copy:
[`recipes/depengine.toml.example`](recipes/depengine.toml.example)), to install
or update the binary from source.

Declare additional tool requirements once with `optional_requires`, then choose
which to include per machine in the local manifest's
`[defaults].optional_dependencies` (`[]`, `["*"]`, or a list of tool names).
The CLI overrides that choice with `--with-optional`,
`--with-optional=fd,ripgrep`, or `--without-optional`. When sharing lockfiles,
use a separate `--lock` path for each selection. See
[optional dependencies](docs/schema-reference.md#optional-dependencies).

depengine can merge these layers:

| Layer | Purpose | Commit it? |
|---|---|---|
| `schema.toml` | Project dependencies and project-owned install rules | Yes |
| `~/.config/depengine/manifest.toml` | Personal recipes and machine defaults | No |
| `<config dir>/depengine/catalog/<name>.toml` | Reusable user-owned recipes, looked up by name | No |
| `recipes/*.toml` | Public Git-versioned recipe library (opt-in, importable) | Yes |
| Binary-embedded fallback catalog | Only `golang` (no automatic Neovim recipe) | Shipped with binary |

Project values win when layers set the same field, and the personal manifest
overrides catalog recipes. By default, tools that exist only in the personal
manifest are ignored. Set `[manifest] allow_new_tools = true` in the manifest
if you want them added to a project run.

Project schemas use `[tools]`. Personal manifests and catalog recipes use
`[packages]`; a catalog recipe declares exactly one package and uses
`recipe_version = 1`. depengine consults catalog recipes only for tools the
project declares and for their transitive `requires`.

The catalog lives under `$XDG_CONFIG_HOME/depengine/catalog` on Linux,
`~/Library/Application Support/depengine/catalog` on macOS, and
`%AppData%\depengine\catalog` on Windows. Use `--catalog` (repeatable) or
`DEPENGINE_CATALOG` to replace those roots; the embedded fallback still
participates. Use `--no-catalog` to disable both.

Both lock versions record the catalog recipe's content digest. Install rejects
missing or changed recipe identity in an existing lock. A non-frozen install without a lock executes the current policy without
creating shared pins. Run a whole-schema `depengine update` to produce a
complete v2 projection. Existing v1 locks are read-only.

`depengine import <recipe.toml>` validates a recipe before writing it into the
first catalog root. It rejects hooks, command-typed fields, and plans that
require arbitrary code; it also requires a checksum for downloaded artifacts
and marks `sha256:auto` as trust-on-first-use. The preview shows the digest a
v2 lock will pin. Import does not verify the recipe's origin.

The repository publishes a [versioned recipe library](recipes/README.md). From
an existing depengine source checkout, review and import a recipe with:

```sh
depengine import recipes/nvim.toml --dry-run
depengine import recipes/nvim.toml
# Or use the checkout as a catalog without copying its files:
depengine validate --catalog "$(pwd)/recipes"
```

For tools published in the [Aqua registry](https://github.com/aquaproj/aqua-registry),
use mise's `aqua` backend without copying release URLs, platform templates or
checksums into depengine TOML. A local `mise` executable is required to **install**
such a recipe; the scaffold itself is offline with an explicit version:

```sh
# Print a reviewable recipe; no files or package-manager settings are changed:
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --version v14.1.1
# Resolve the current version via mise, then write a NEW file (never overwrite):
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --latest --output recipes/ripgrep.toml
# Find differing versions in all Aqua-backed catalog recipes without installing:
depengine catalog check-updates --catalog "$(pwd)/recipes" --json
```

`--latest` and `check-updates` query mise's configured Aqua registry and may
access the network; neither upgrades packages or rewrites existing recipes.
The generated TOML selects `asdf` with `backend = "aqua"`, so depengine remains
responsible for method selection and state while mise owns artifact discovery
and any checksum/provenance verification its registry entry enables. depengine
runs `mise install`, **not** `mise use -g`; to activate a tool in a shell use
mise's own project configuration or `mise exec`. A pinned version in the recipe
is **not** a depengine lock pin for the mise artifact, registry revision,
transitive dependencies or verification policy; review the source and see
[support boundaries](docs/support-boundary.md).

For ordinary package identifiers, the same command can generate explicit
candidates without writing TOML by hand:

```sh
depengine catalog new fd --description "Fast file finder" \
  --from pacman:fd --from apt:fd-find --from cargo:fd-find
```

Use `--output recipes/fd.toml` to create a new recipe after review. Sources are
explicit, ordered and not discovered; native manager candidates have a host
family gate derived from the existing native registry. Unsupported or ambiguous
sources are rejected. Complex methods, existing recipes, and platform-specific
variants remain manually curated. `--version` and `--latest` are Aqua-only.
The scaffold validates the recipe, not actual package availability. On each
machine, use `depengine why --all --json` and `depengine validate --check-env`
with the intended project schema and catalog to inspect current-host coverage.

Run `depengine catalog audit --catalog "$(pwd)/recipes"` before publishing or
adopting a catalog directory. It validates all local TOML recipes (including
shadowed ones) without executing methods or contacting upstreams. See the
[authoring and community distribution guide](recipes/CONTRIBUTING.md) for
revision pinning, review and trust boundaries.

The Git directory is not an automatic catalog source. An import copies a
reviewed file into the user catalog; `--catalog` selects a directory explicitly.
Neovim is not embedded, so it must be opted into this way. A `[tools.nvim]`
declaration without an imported or personal recipe uses only its project and
manifest methods plus normal native inference, not a hidden recipe. Recipe
updates require an explicit re-import or a working-tree update.

Self-management uses `depengine self update` with its own project-schema recipe
instead of a catalog recipe, because source builds execute code and catalog
recipes stay declarative.

See [manifest merge rules](docs/schema-reference.md#manifest-merge-rules) and
[catalog recipes](docs/schema-reference.md#catalog-recipes) for the field-level
behavior.

## Common commands

| Command | Purpose |
|---|---|
| `depengine init` | Create `schema.toml` |
| `depengine tutorial` | Run a guided, read-only first walkthrough |
| `depengine import <recipe.toml>` | Validate and add a recipe to the catalog |
| `depengine catalog list` | List effective catalog recipes and their sources |
| `depengine catalog audit` | Audit all local catalog recipes, including shadowed files |
| `depengine catalog new` | Scaffold a reviewable recipe from explicit package identifiers or Aqua |
| `depengine catalog check-updates` | Compare Aqua-backed recipes with upstream version metadata without installing |
| `depengine validate` | Validate configuration without installing |
| `depengine install` | Install declared tools |
| `depengine check <tool>` | Check one tool |
| `depengine status` | Show recorded install state |
| `depengine doctor` | Diagnose the host, layers, managers, elevation, and lock |
| `depengine why <tool>` | Show which method would be chosen and why, or pending state-root recovery |
| `depengine explain <term>` | Look up a schema field, method, or error code offline |
| `depengine diff` | Compare two state files |
| `depengine audit` | Reconcile schema, lock, state, and host identity; report pending recovery |
| `depengine remove <tool>` | Remove a tool |
| `depengine forget <tool>` | Remove tracked state or explicitly release an unresolved install attempt after inspecting the host; does not uninstall |

| `depengine update` | Resolve lockable mutable references and write `depengine.lock` |
| `depengine self update` | Rebuild and atomically replace the running executable from source |
| `depengine upgrade` | Deprecated: upgrade using the lockfile where supported |
| `depengine graph` | Show tool dependencies |
| `depengine undo` | Deprecated: restore a previous install snapshot |
| `depengine sbom` | Deprecated: export CycloneDX or SPDX SBOM data |
| `depengine bundle export` | Deprecated: export locked artifacts for offline use |
| `depengine completion <shell>` | Print a completion script for bash, zsh, fish, or PowerShell |

**Lifecycle deprecation:** `upgrade` and `undo` (including `rollback`) remain
available with their existing safety checks during a compatibility window of at
least six months after the first release announcing this deprecation. Removal
requires a separately announced release; no removal date is set. For updates,
inspect `depengine status` and `why`, then use the responsible package manager
and check the resulting state. To revert a change, inspect `undo --list` and the
host, then use the responsible manager's version or rollback mechanism for each
tool. Backend operations may not restore depengine's recorded state or provide
an equivalent rollback; inspect with `status` and `audit` afterwards. Never
assume a snapshot authorizes removal of externally installed or shared tools.

**Export deprecations:** `sbom` and `bundle export` are deprecated as of the
release that announces this change. Both remain functional with their existing
contracts for at least six months after that release; no removal date is set.
Use the responsible manager's inventory or an external SBOM tool, and
`depengine install --frozen-lockfile` with a readable v2 lock. For offline use,
mirror or vendor the artifacts through the responsible manager.

**Externally present packages are not automatically owned.** If an install
finds a previously untracked package already satisfied, depengine records it
with `observed_only: true` and reports `observed` in `status`. It does **not**
treat this as authorization to remove, undo, upgrade, or implicitly repair the
package. `depengine forget <tool>` drops the observation but leaves the
external package untouched. To let depengine install and subsequently manage
the tool, first remove the external installation yourself, then `forget` and
`install`. A fresh `install` while the external package remains simply observes
it again. For records without an installation schema path, including legacy
records, `remove` refuses to remove the tool or release its resources, even if
the target is absent. Inspect the responsible package manager and use
`depengine forget <tool>` only to discard tracking. Deprecated `undo` applies
the same provenance gate to additions since its snapshot: records without
`OwnerSchemaPath` are preserved and reported, not removed.
A recorded schema path is not proof of exclusive physical ownership;
shared-target and identity checks still apply.
Removing a tool does not automatically uninstall its prerequisites or remove
package sources it used. Inspect them and use the responsible manager when
they are no longer needed.

**State-root ownership boundary:** schemas that share one depengine state are
checked for exact same-manager/same-package aliases. Independent
`XDG_STATE_HOME` roots publish their tracked kind/package pairs to a best-effort
per-user registry, and removal or an incompatible replacement refuses while
another live root still tracks the same pair. When no package is recorded,
removal and undo use the logical tool name for this check. Mutating installs,
removal and undo refuse if the registry or a registered state file cannot be
read; repair access or inspect the responsible package manager before proceeding.
The registry is per OS user
and per `XDG_CONFIG_HOME`, matches only recorded kind plus package, and is not
physical ownership: alternate configuration namespaces, cross-manager aliases
and cross-kind overlaps remain unproven. Keep one canonical state root for
schemas that share package-manager resources, and inspect other installations
before destructive changes. See the [cross-state removal refusal](docs/research/2026-11-23-cross-state-refusal-030.md)
and the [cross-state replacement refusal](docs/research/2026-11-23-cross-state-install-031.md).

The complete command and flag reference is in
[`docs/cli-reference.md`](docs/cli-reference.md).

## Install methods

depengine currently supports:

| Group | Methods |
|---|---|
| Native | `native`, plus package-manager aliases such as `apt`, `pacman`, `dnf`, `brew`, `port`, `winget`, `scoop`, `choco` |
| Languages | `cargo`, `go`, `pip`, `pipx`, `uv`, `npm`, `pnpm`, `bun`, `gem`, `yarn`, `yarn-berry`, `composer`, `apm` |
| Toolchains | `rustup` |
| Desktop | `flatpak`, `snap`, `vscode`, `vscodium`, `cask`, `mas`, `appman` |
| Specialized | `sdkman`, `pacstall`, `aur`, `conda`, `asdf`, `nix`, `container`, `appimage`, `android`, `deb`, `msi`, `exe`, `msix`, `appx`, `macpkg`, `dmg` |
| Artifacts/builds | `git`, `local`, `github`, `http` |

`native` detects the host package manager. A tool can also name a uniquely
identifying or explicitly disambiguated manager directly when package names
differ by distro. The shared pkg executable is not a global method alias;
use it only as a clan-scoped pkg_overrides key. On macOS, `native` defaults
to Homebrew; MacPorts is an explicit alternative with examples in the
[schema reference](docs/schema-reference.md).

`deb` installs a downloaded package through dpkg, records its package/version/architecture identity, and removes only that recorded package after confirming the identity still matches. It requires an explicit package-compatible distro target outside the Debian family.

## Lockfile and dry run

A lockfile records how depengine resolved each tool, so another machine can
replay the same choices. It is optional for a normal install, but
`--frozen-lockfile` and offline bundles need one.

### Lock path

Lock paths are per schema, even when several schemas share a directory.
`schema.toml` uses `depengine.lock`; an alternate name such as `desktop.toml`
uses `desktop.toml.lock`. The mapping depends only on the schema filename, not
on how many schemas are present. `update`, `install`, `upgrade`, `status`,
`audit`, `doctor`, and `sbom` use the same default; pass
`--lock path/to/custom.lock` to choose an explicit path. The SBOM uses the
schema recorded in state when no `--lock` is supplied.

If an older project used `depengine.toml` or `depends.toml`, check which schema
generated `depengine.lock` before moving it. Rename it to the matching
`<filename>.lock` only when that provenance is known; otherwise regenerate it
with `depengine update --schema <filename>`. Frozen installs do not fall back to
a neighboring legacy lock. When you rename a schema, move its lock explicitly or
regenerate it. Symlink aliases count as separately named schemas unless they
share the same explicit `--lock`.

Lockfile isolation does not arbitrate conflicting global installs. Concurrent
`update` and non-dry-run `install` operations that use the same lock path are
serialized for the full read/resolve/execute or update operation by an OS file lock. A
hidden sidecar, `.<lockfile-name>.depengine-txn`, is created next to the lock.
Leave it in place; add `.*.depengine-txn` to your Git ignore rules if you want it
ignored. A crash releases the OS lock, and a second invocation may wait for an
active installation. Separate lock paths are independent.

### What gets pinned

`depengine.lock` v2 stores an immutable or explicitly delegated projection of
each selected resolved install plan. `depengine update` is the only lockfile
writer and fails instead of writing a partial lock if any tool cannot be
represented by a supported immutable or delegated entry. Delegated entries do
not pin versions. Without a current lock, non-frozen installs do not implicitly
replace a drifted target.
`install --frozen-lockfile` and
`upgrade` replay that pinned plan and reject schema intent or resolved identity
drift; they do not re-resolve mutable selectors to fill gaps. For tracked tools
whose versions are outdated, `upgrade` performs the replacement even when an
adapter can only observe that the target is present, not verify its version.

Legacy v1 lockfiles remain readable with their method-specific guarantees
(resolved checksums/releases, Git commits, container digests, and supported
npm/pnpm/Yarn Classic package versions). A successful whole-schema update
rewrites them as v2. `depengine update --profile` requires a readable v2 lock;
without one it fails before candidate resolution and leaves the lock unchanged.
On an existing v2 lock, a profiled update carries forward omitted
entries only when the resulting projection still exactly covers every
non-virtual tool in the current whole-schema install closure; otherwise it
fails and requires a whole-schema
update. Exact package versions still do not lock transitive dependency graphs.

```sh
depengine update
depengine install --frozen-lockfile
```

### Dry run

`depengine install --dry-run` plans the operation without running install
adapters or hooks. It does not write state, lock data, package-source changes,
or download-cache entries. Planning may still perform read-only probes and
network resolution.

See [support boundaries](docs/support-boundary.md) for the current reproducibility limits.

## Offline artifact bundles

> **Deprecated.** Offline bundle export remains available for at least six
> months after the announcing release; no removal date is set. Prefer
> `depengine install --frozen-lockfile` with a readable v2 lock, or mirror and
> vendor artifacts through the responsible manager.

An offline bundle carries the payloads for eligible artifacts already identified
by a v2 `depengine.lock`. First create or refresh the lock, then export its
locked artifacts to a new directory:

```sh
depengine update
depengine bundle export --lock depengine.lock --output ./depengine-bundle
```

Export requires a readable v2 lock and a destination directory that does not
already exist. It fetches each eligible locked artifact, verifies its literal
SHA-256 checksum, and writes the payloads and bundle manifest. Only HTTP/GitHub
locked artifacts with a fixed `sha256:<hex>` checksum are eligible. Missing
checksums and signature-backed artifacts are rejected; signature material is
not included or verified by this bundle format.

The bundle is bounded to these artifact bytes. It does not make dependency
resolution or external package managers offline: package-manager metadata,
transitive package graphs, repositories, and other install inputs may still
need network access. A frozen lock constrains only identities represented by
the lock; it is not a universal offline or reproducibility guarantee.

See [support boundaries](docs/support-boundary.md#offline-artifact-bundles) for
the exact limits.

On the target machine, make the project's schema, v2 lockfile, and exported
directory available, then consume matching locked artifact payloads with:

```sh
depengine install --frozen-lockfile --bundle ./depengine-bundle
```

Bundle use requires a current frozen v2 lock. Installation checks that the
bundle artifact identities and checksums match the locked artifacts it will
use; invalid, missing, or mismatched entries fail before execution. The bundle
does not replace the schema or lockfile.

## Downloads and trust

`github` is the preferred method for GitHub release assets:

```toml
[tools.yq.github]
repo  = "mikefarah/yq"
asset = "yq_{os_any}_{arch_any}"
```

Use `local` for project-vendored files and archives, and `http` for direct
downloads. Artifact methods can verify fixed checksums; some methods also
support release-asset checksum discovery or signatures.

Credentials must not be embedded in HTTP(S) URLs. Private GitHub methods,
private HTTPS `git` methods, Git-backed Cargo sources, container image pulls,
and HTTP-backed artifact methods (`http`, `appimage`, `android`, `msi`, `exe`,
`msix`, `appx`, `macpkg`, and `dmg`) can
declare typed env-backed secret references so the credential is part of project
intent without storing its value. HTTP-backed artifact credentials are scoped to the
specific primary/checksum/signature request and require HTTPS for remote URLs
(plain HTTP is allowed only on loopback). Git uses its value as a scoped
Bearer token for clone, fetch, and same-origin recursive submodules. Cargo Git
sources are prefetched with the same scoped transport, then installed from the
local checkout so Cargo and crate build scripts do not receive the credential.
Without a typed GitHub reference, `GITHUB_TOKEN`, `GH_TOKEN`, or existing `gh`
authentication remain available for compatibility.

See [security](docs/security.md) before using hooks, build commands, mutable
downloads, or custom package sources.

## Editor support

[`schema/depengine.schema.json`](schema/depengine.schema.json) provides editor
completion and validation for `schema.toml`. For Taplo in VS Code:

```json
{
  "taplo.schema.enabled": true,
  "taplo.schema.url": "https://raw.githubusercontent.com/Khorea1/depengine/master/schema/depengine.schema.json"
}
```

## Platform notes

Release builds use `CGO_ENABLED=0`, so Linux artifacts do not link libc through
cgo. They still use the operating system's normal kernel and system interfaces.

Host detection is native Go on every supported platform. depengine reads
standard OS metadata directly and may run narrow read-only probes such as
`uname`, `sw_vers`, `ldd`/`getconf`, or `cmd.exe` through the shared runner. A
POSIX shell is not required for host detection.

The [platform support matrix](docs/platform-matrix.md) records which flows were
exercised, where, and what remains unverified. It is the authority for support
claims; CI coverage and container lifecycles do not imply parity for every
adapter. Notably, Windows CI exercises Chocolatey but not winget, Scoop or MSI;
Termux runs as an x86_64 rootfs rather than the Android app sandbox; and the
dotfiles repositories that consume depengine are external to this project.

## Environment variables

| Variable | Purpose |
|---|---|
| `DEPENGINE_LANG` | Opt-in CLI language for command summaries (`en` default, `pt`). Locale variables are ignored; flags, errors and logs stay English. |
| `DEPENGINE_DETECT_SCRIPT` | Deprecated explicit legacy host-detector override; normal detection is native Go |
| `DEPENGINE_MANIFEST` | Override the personal manifest path |
| `DEPENGINE_CATALOG` | Override catalog roots (path list; `--catalog` wins) |
| `DEPENGINE_CACHE_MAX_BYTES` | Download-cache size limit; `0` disables eviction |
| `DEPENGINE_DOWNLOAD_MAX_BYTES` | Maximum bytes accepted per HTTP artifact download (default 4 GiB; positive values override) |
| `DEPENGINE_DOWNLOAD_HEADER_TIMEOUT` | Maximum wait for response headers during `bundle export` (Go duration, default `30s`) |
| `DEPENGINE_DOWNLOAD_IDLE_TIMEOUT` | Maximum gap between received bytes during `bundle export` (Go duration, default `60s`) |
| `XDG_CONFIG_HOME` | Base directory for the personal manifest and catalog |
| `XDG_CACHE_HOME` | Base directory for downloads |
| `XDG_STATE_HOME` | Base directory for state |
| `XDG_DATA_HOME` | Unix base directory for user-scope tool placement |
| `GITHUB_TOKEN` / `GH_TOKEN` | GitHub API and private release authentication |
| `NO_COLOR` / `FORCE_COLOR` | Control ANSI color output |
| `DEPENGINE_TRACE_ID` | Trace ID passed to subprocesses |
| `DEPENGINE_LOG_JSON` | Set to `1` for JSON logs |

When the home directory is unavailable and the XDG state or cache base is not
set, depengine uses a per-user private fallback: a checked directory below the
system temporary directory on Unix, or the OS-provided per-user cache directory
on Windows and other platforms. If that private location cannot be resolved or
validated, state and cache operations fail with a filesystem error; depengine
does not fall back to shared temporary paths or the current working directory.

## Troubleshooting

Start with `depengine doctor`. It reports the detected host, configuration
layers, available managers, elevation, and lock state without changing anything.

| Symptom | First check |
|---|---|
| `depengine: command not found` | Add the install directory, often `~/.local/bin`, to `PATH`, then open a new shell. |
| `schema.toml` is rejected | Run `depengine validate`. The error includes `line:column`, a minimal example, and a docs link. Use `depengine explain <term>` for field help. |
| One tool fails while others install | Run `depengine why <tool>` to see candidate selection and `depengine doctor` to check manager availability. |
| `--frozen-lockfile` rejects the lock | Run `depengine update`, review the change, and commit the refreshed lock. |
| `install`, `remove` or `undo` is blocked by an `unresolved install attempt` | An earlier installer may have been interrupted after changing the host. Ensure the previous installer and its child processes have stopped. Inspect package inventory and external side effects; clean up manually if needed, then explicitly `depengine forget <tool>` to acknowledge the uncertainty. This does not uninstall packages. |
| `remove`, `undo` or `forget` is blocked by an unresolved preparation or replacement transaction | Stop previous installers and their descendants, inspect the host, then resume recovery with `install` using the original schema and matching lockfile when applicable. `--force` does not bypass the guard. If an ordinary attempt coexists with a WAL, `forget <tool>` acknowledges only that attempt; tracking and ownership remain until recovery. Inspect with `depengine audit` or `depengine why <tool>`. |
| A hook or build command is blocked | Review the code, then rerun with `--allow-arbitrary-code`. |
| Windows refuses to replace the executable | Use a release artifact or rerun the bootstrap script; Windows cannot swap a running binary. |

The [troubleshooting guide](docs/troubleshooting.md) maps exact messages and
exit codes (`0` success, `1` tool failure, `2` schema error, `3` runtime error).

## Documentation

| Document | Use it for |
|---|---|
| [`docs/schema-reference.md`](docs/schema-reference.md) | Schema syntax and install methods |
| [`docs/cli-reference.md`](docs/cli-reference.md) | Commands and flags |
| [`docs/cheatsheet.md`](docs/cheatsheet.md) | Copyable examples |
| [`docs/troubleshooting.md`](docs/troubleshooting.md) | Exit codes and fixes for common messages |
| [`docs/support-boundary.md`](docs/support-boundary.md) | What depengine can and cannot guarantee |
| [`docs/platform-matrix.md`](docs/platform-matrix.md) | Platform priorities, exercised flows and remaining gaps |
| [`docs/security.md`](docs/security.md) | Trust, arbitrary code, checksums, credentials |
| [`docs/compatibility.md`](docs/compatibility.md) | File-format version policy |
| [`GLOSSARY.md`](GLOSSARY.md) | Shared domain vocabulary and term distinctions |
| [`docs/architecture.md`](docs/architecture.md) | Internal packages and execution flow |
| [`docs/development.md`](docs/development.md) | Where project notes and design records belong |
| [`docs/testing.md`](docs/testing.md) | Property tests, fuzzing, security checks and reproduction |
| [`docs/alternatives.md`](docs/alternatives.md) | Where depengine fits against metapac, mise, aqua, Nix, and Brewfile |
| [`docs/roadmap.md`](docs/roadmap.md) | Unfinished project work |
| [`recipes/README.md`](recipes/README.md) | Recipe library, usage, and contribution rules |
| [`docs/design/`](docs/design/) | Accepted ADRs and design records |

## Development

Run `scripts/setup-hooks.sh` once in each worktree to enable local commit and
push checks. The commit hook builds and vets the staged files. The push hook
builds, vets, race-tests, and lints each commit tip being pushed. Both require
Go; pushing also requires `golangci-lint`.

| Task | Command |
|---|---|
| Build | `go build -o depengine .` |
| Unit tests | `go test ./...` |
| Race tests | `go test -race ./...` |
| Vet | `go vet ./...` |
| Lint | `golangci-lint run` |
| CLI integration tests | `go test ./tests/integration` |
| Container matrix | `./tests/integration/run.sh` |

The container matrix builds distro images and needs Docker or Podman plus
network access. The CLI integration tests build a temporary binary and exercise
it against real schema files.

## Contributing

- Keep parsing, graph ordering, and execution in their existing packages. Do not
  call package managers from CLI code; adapters use `internal/run.Runner`.
- Add tests for behavior changes and update the schema reference when a field or
  method changes.
- After changing a command or flag, regenerate the CLI reference with
  `UPDATE_CLI_DOCS=1 go test ./internal/app -run TestCLIDocsGolden`.
- Keep the environment-variable table in this README identical to the one in
  [`docs/cli-reference.md`](docs/cli-reference.md).
- Put accepted design decisions in [`docs/design/`](docs/design/) and temporary
  task notes in `.dev/`. See [project documentation](docs/development.md) for the
  full placement rules.

## License

[GNU General Public License v3 or later](LICENSE)
