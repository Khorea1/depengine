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

A project declares its tools in `schema.toml`. depengine picks an install method
that works on the current machine and can try the next configured method when it
is safe to do so. If an install may have changed the host, depengine stops
rather than guessing. Methods include native package managers, language package
managers, GitHub releases, direct downloads, Git builds and Flatpak.

[Experimental Lua declarations](docs/design/lua/uso.md) are available for
projects, personal manifests and catalog recipes. Try
`depengine init --schema depends.lua --add fd,bat --dry-run` to preview a project.

The [experimental external npm adapter](docs/design/lua/npm.md) works with
either TOML or Lua declarations. It requires an explicit local path and SHA-256
pin. The built-in Go adapter remains the default.

It ships as one Go executable for Linux, macOS and Windows. What was tested
where: [platform matrix](docs/platform-matrix.md).

```sh
depengine init --add "zsh,bat,nvim,ruff"
depengine validate
depengine install
depengine status
```

Install depengine: [docs/installation.md](docs/installation.md).

## Quick start

Create `schema.toml` in the project root:

```toml
schema_version = 1

[tools]
simple = ["bat"]
```

`simple` declares tools whose native package name equals the tool name. Then:

```sh
depengine validate   # exit 0 when the schema is valid
depengine install
depengine status     # what depengine recorded
```

Commit `schema.toml`. Contributors run `depengine install` after cloning and get
the same tools through whatever methods their machine supports.

Add tools to an existing schema without editing TOML or installing anything:

```sh
depengine add bat ripgrep --dry-run  # review the resulting schema
depengine add bat ripgrep
depengine why ripgrep --fields      # inspect candidates and field origins
```

Each new declaration records only the tool identity; it selects no installation
method. A catalog recipe or manifest can supply methods. Without one, add an
explicit method (for example `native = "ripgrep"`) or the tool remains inert.
Review the effective candidates with `why`; package availability is not verified.
For an Aqua-based catalog recipe,
use `depengine catalog new NAME --from aqua:OWNER/REPO --version VERSION`
and review its output before importing it. This delegates to mise; it does not
translate Aqua registry metadata into native depengine methods.

When package names differ per manager, or a tool comes from a language
ecosystem:

```toml
[tools]
fd = { apt = "fd-find" }
ruff = { python = true }
```

If an install fails, run `depengine doctor` first: it reports the host, the
configuration layers and the available managers without changing anything. Then
see [troubleshooting](docs/troubleshooting.md). Conditions, hooks, dependencies,
archives, checksums and every method: [schema reference](docs/schema-reference.md).

## How it works

1. **Parse.** `internal/config` reads and validates the schema, the personal
   manifest and catalog recipes.
2. **Order.** `internal/graph` sorts tools by `requires` and rejects cycles.
3. **Execute.** `internal/exec` tries each tool's candidate methods in order,
   skips those whose conditions do not match, and calls the adapter.

Package boundaries and execution flow: [architecture](docs/architecture.md).

## Commands

| Purpose | Commands |
|---|---|
| Start | `init`, `tutorial`, `validate` |
| Install | `install`, `update`, `check <tool>`, `status`, `remove <tool>`, `forget <tool>` |
| Diagnose | `doctor`, `why <tool>`, `explain <term>`, `audit`, `diff`, `graph` |
| Catalog | `import <recipe.toml>`, `catalog list\|audit\|new\|check-updates` |
| Maintain | `self update`, `completion <shell>` |

`upgrade`, `undo`, `sbom` and `bundle export` are deprecated
([policy](docs/compatibility.md#command-deprecations)). All flags, exit codes
and environment variables: [CLI reference](docs/cli-reference.md).

## Install methods

| Group | Methods |
|---|---|
| Native | `native` and manager aliases: `apt`, `pacman`, `dnf`, `brew`, `port`, `winget`, `scoop`, `choco` |
| Languages | `cargo`, `go`, `pip`, `pipx`, `uv`, `npm`, `pnpm`, `bun`, `gem`, `yarn`, `yarn-berry`, `composer`, `apm` |
| Toolchains | `rustup` |
| Desktop | `flatpak`, `snap`, `vscode`, `vscodium`, `cask`, `mas`, `appman` |
| Specialized | `sdkman`, `pacstall`, `aur`, `conda`, `asdf`, `nix`, `container`, `appimage`, `android`, `deb`, `msi`, `exe`, `msix`, `appx`, `macpkg`, `dmg` |
| Artifacts and builds | `git`, `local`, `github`, `http` |

Per-method fields and selection rules: [schema reference](docs/schema-reference.md#method-reference).

## Documentation

| Scope | Document |
|---|---|
| **Use** | [Installing depengine](docs/installation.md) · [Cheatsheet](docs/cheatsheet.md) · [Schema reference](docs/schema-reference.md) · [Troubleshooting](docs/troubleshooting.md) |
| **Layers** | [Schema, manifest and catalog](docs/catalog.md) · [Recipe library](recipes/README.md) · [Writing recipes](recipes/CONTRIBUTING.md) |
| **Reproduce and remove** | [Lockfile](docs/lockfile.md) · [Removal and ownership](docs/lifecycle.md) · [Support boundaries](docs/support-boundary.md) |
| **Trust** | [Security](docs/security.md) |
| **Reference** | [CLI](docs/cli-reference.md) · [Glossary](GLOSSARY.md) · [Format compatibility](docs/compatibility.md) · [Platform matrix](docs/platform-matrix.md) |
| **Project** | [Architecture](docs/architecture.md) · [Development](docs/development.md) · [Testing](docs/testing.md) · [Alternatives](docs/alternatives.md) · [Roadmap](docs/roadmap.md) · [Design records](docs/design/) · [Changelog](CHANGELOG.md) |

## Development

```sh
go build -o depengine .
go test -race ./...
go vet ./... && golangci-lint run
scripts/setup-hooks.sh    # once per worktree: local commit and push gates
```

Contribution rules and the container test matrix: [docs/development.md](docs/development.md).

## License

[GNU General Public License v3 or later](LICENSE)
