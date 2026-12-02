# Recipe library

These standalone `recipe_version = 1` TOML files are the public, Git-versioned
catalog for depengine. You can review, copy, amend, and contribute them without
compiling a new depengine binary. Each `*.toml` file declares exactly one
`[packages.<name>]` entry, and its filename matches that name.

Only [`golang.toml`](golang.toml) is also embedded in the binary. Every other
recipe is opt-in: import it into your user catalog or pass this checkout with
`--catalog`.

## Recipe index

| Recipe | Declared methods |
|---|---|
| [`golang.toml`](golang.toml) | Native managers, AUR, and version-resolved Go Linux amd64 HTTP with publisher SHA-256 |
| [`nvim.toml`](nvim.toml) | Native managers, AUR, Flatpak, Snap, and checksum-pinned AppImage/GitHub archives |
| [`br.toml`](br.toml) | Publisher Homebrew tap |
| [`bun-runtime.toml`](bun-runtime.toml) | npm, pnpm |
| [`buku.toml`](buku.toml) | pipx, uv |
| [`bat.toml`](bat.toml) | Native managers, AUR, Cargo |
| [`black.toml`](black.toml) | pipx, uv |
| [`bottom.toml`](bottom.toml) | Native managers, AUR, Cargo |
| [`codex-acp.toml`](codex-acp.toml) | scoped npm package |
| [`delta.toml`](delta.toml) | Native managers, AUR, Cargo |
| [`fd.toml`](fd.toml) | Native managers, AUR, Cargo |
| [`fzf.toml`](fzf.toml) | Native managers, AUR, Go |
| [`gomi.toml`](gomi.toml) | AUR, Homebrew |
| [`gh.toml`](gh.toml) | Native managers, AUR, Go |
| [`golangci-lint.toml`](golangci-lint.toml) | Native managers, AUR, Go |
| [`helm.toml`](helm.toml) | Native managers, AUR, Go |
| [`httpie.toml`](httpie.toml) | Native managers, pipx, uv |
| [`hyperfine.toml`](hyperfine.toml) | Native managers, AUR, Cargo |
| [`jq.toml`](jq.toml) | Native managers, AUR |
| [`just.toml`](just.toml) | Native managers, AUR, Cargo |
| [`kitty.toml`](kitty.toml) | Native Linux packages |
| [`lf.toml`](lf.toml) | Native managers, Go |
| [`lsd.toml`](lsd.toml) | Native managers, Cargo |
| [`matugen.toml`](matugen.toml) | Arch native, Cargo |
| [`nodejs.toml`](nodejs.toml) | Native Linux, Homebrew |
| [`omp.toml`](omp.toml) | AUR, publisher Homebrew tap |
| [`k9s.toml`](k9s.toml) | Native managers, AUR, Go |
| [`kubectl.toml`](kubectl.toml) | Native managers, checksum-pinned Linux/macOS raw binaries |
| [`lazydocker.toml`](lazydocker.toml) | Native managers, AUR, Go |
| [`lazygit.toml`](lazygit.toml) | Native managers, AUR, Go |
| [`organize.toml`](organize.toml) | pipx, uv |
| [`php-cs-fixer.toml`](php-cs-fixer.toml) | Composer |
| [`pre-commit.toml`](pre-commit.toml) | pipx, uv |
| [`prettier.toml`](prettier.toml) | npm, pnpm, Bun |
| [`ripgrep.toml`](ripgrep.toml) | Native managers, AUR, Cargo |
| [`rubocop.toml`](rubocop.toml) | RubyGems |
| [`ruff.toml`](ruff.toml) | pipx, uv |
| [`shfmt.toml`](shfmt.toml) | Native managers, AUR, Go |
| [`starship.toml`](starship.toml) | Native managers, AUR, Cargo |
| [`sqlite3.toml`](sqlite3.toml) | Native Arch/Debian, Homebrew |
| [`taskwarrior.toml`](taskwarrior.toml) | Native package managers |
| [`tldr.toml`](tldr.toml) | Native tealdeer package, Cargo |
| [`usql.toml`](usql.toml) | AUR, Go |
| [`wt.toml`](wt.toml) | Native Homebrew/WinGet, AUR, Cargo |
| [`yq.toml`](yq.toml) | Native managers, AUR, Go |
| [`zellij.toml`](zellij.toml) | Native managers, AUR, Cargo |
| [`zoxide.toml`](zoxide.toml) | Native managers, AUR, Cargo |

Together the library exercises every portable method family that can be
declared without platform-specific installer knowledge: `native`, `aur`,
`cargo`, `go`, `npm`, `pnpm`, `bun`, `pipx`, `uv`, `gem`, `composer`,
`flatpak`, `snap`, `appimage`, `github`, and `http`.

Recipes do not duplicate a method label, and each names only the managers where
the project is actually published. Dedicated platform installers (`deb`, `msi`,
`dmg`, `pkg`, `exe`, `msix`, `appx`, `android`) remain project-specific because
their identity is tied to one host and one publisher.

Methods that execute arbitrary code (`git` with `build`), reference
operator-local files (`local`), or use a machine-specific image (`container`)
belong in a project schema or personal manifest, never in a shared declarative
recipe.

Seventeen portable recipes were adapted from the dotfiles manifest on
2026-11-22: the first five (`lf`, `organize`, `tldr`, `usql`, `wt`) and a second
review adding twelve more (`br`, `buku`, `bun-runtime`, `codex-acp`, `gomi`,
`kitty`, `lsd`, `matugen`, `nodejs`, `omp`, `sqlite3`, `taskwarrior`). The
[adoption review](../docs/research/2026-11-22-dotfiles-recipe-review.md)
records provenance, omitted host-specific methods and candidates left for
further review. `wt` only installs the executable; optional shell integration
(`wt config shell install`, or `git-wt` on Windows) is a separate user action.

## How a recipe becomes an install

A recipe supplies method candidates for a tool. It does not declare that tool in
your project. Keep both layers explicit:

```toml
# schema.toml
schema_version = 1

[tools]
nvim = {}
```

Lookup is by exact tool name: `nvim` uses `nvim.toml`. The recipe is merged
below the project schema, so project fields win conflicts. depengine consults
catalog recipes only for names the project declares and for their transitive
`requires`.

## Browse the effective catalog

```sh
depengine catalog list                         # default user catalog + builtins
depengine catalog list --catalog "$(pwd)/recipes" # use this checkout
# For tools and automation:
depengine catalog list --catalog "$(pwd)/recipes" --json
```

The listing is sorted by recipe name and shows the winning source. Its JSON
output additionally includes the canonical `sha256:` recipe digest and root
index (`-1` for an embedded recipe). Earlier roots shadow later roots; catalog
files are checked with the same parser and declarative policy as normal lookup.
Invalid or unreadable recipes fail the entire listing with exit code 2 instead
of being silently shown as installable. This explicit discovery command scans
catalog directories; ordinary project resolution still only looks up requested
names.

## Audit the recipe library

```sh
depengine catalog audit --catalog "$(pwd)/recipes"
depengine catalog audit --catalog "$(pwd)/recipes" --json
```

The audit checks **all** local TOML recipes, including files shadowed by earlier
roots, and fails on unsafe or invalid entries. It reports source, canonical
digest, candidates, declared-origin warnings and errors in JSON. It does not
fetch artifacts or authenticate publishers. An absent platform-default catalog
is an empty audit; explicit catalog roots must exist.

For creation, maintenance, review and distribution through official or
independent community Git repositories, see
[`CONTRIBUTING.md`](CONTRIBUTING.md). The same offline audit command works for
both; no central registry is needed.

## Using a recipe

A project still declares the tool in `schema.toml`. Then choose one of these
paths.

### Import into your user catalog

Inspect the recipe, preview the import, then write it:

```sh
depengine import recipes/nvim.toml --dry-run
depengine import recipes/nvim.toml
```

The original bytes are copied to your user catalog. Future Git updates are not
applied automatically; re-import or update the file to pick them up.

### Use the checkout directly

To use the whole checked-out directory without copying files, pass its absolute
path when you run a project command:

```sh
depengine validate --catalog "$(pwd)/recipes"
depengine install --catalog "$(pwd)/recipes"
```

`--catalog` replaces the default filesystem catalog roots for that invocation.
It only looks up project-requested names and their `requires` dependencies; it
does not trust or import files implicitly. Use a pinned Git checkout when
reproducibility matters.

### Check integrity and updates

`depengine import --expected-digest` can verify a digest obtained from a trusted
source. A v2 lockfile records recipe digests, so later recipe changes are
detected by `--frozen-lockfile`.

Release-artifact recipes pin a literal SHA-256 and an explicit release tag. When
bumping one, update the tag, every asset URL or pattern, and every checksum
together. Shipped recipes use literal SHA-256 values; `sha256:auto` is accepted
for operator-owned recipes but warns that integrity is trust-on-first-use.

## Managing depengine itself

The depengine executable is not a catalog recipe: source builds run commands,
and recipes are declarative. Update it with `depengine self update`
([installation](../docs/installation.md#update); recipe copy:
[`depengine.toml.example`](depengine.toml.example)).

## Common problems

| Symptom | Check |
|---|---|
| The recipe is ignored | The project must declare the tool. The filename stem and the declared package name must match exactly. |
| Import rejects a hook or command field | Move executable configuration to the project schema or personal manifest. Shared recipes are declarative. |
| Import rejects a downloaded artifact | Add a checksum. `sha256:auto` is accepted with a trust-on-first-use warning, but shipped recipes must use a literal SHA-256. |
| A frozen install reports a digest change | Review the recipe change, re-import if appropriate, then refresh the lock with `depengine update`. |
| A method is not available on the host | Run `depengine why <tool>` and `depengine doctor`. The recipe may not publish a method for that manager or platform. |
| A recipe name resolves to the wrong file | Rename the file to the exact package name, or import the correct recipe. |

## Contributing

Creation, audit, review and distribution:
[CONTRIBUTING.md](CONTRIBUTING.md). In short:

- One portable file name, exactly one recipe, no project-specific `requires`.
- Extend an existing method with `when` or distribution overrides before adding
  a near-duplicate; never declare the same method label twice.
- Prefer portable manager aliases, with platform conditions, and claim only
  repositories that publish the tool.
- Every shared recipe passes `depengine import <file> --dry-run`: hooks,
  arbitrary-code plans, command fields and credential references are rejected,
  and downloads need checksums (literal SHA-256 in shipped recipes).
- Run `go test ./internal/app ./tests/integration` from the repository root,
  and update this README when changing a shipped recipe. The tests check that
  bundled files match their public copies, that recipes stay declarative with
  literal checksums, and that the library covers every portable method family.

## License

[GNU General Public License v3 or later](../LICENSE)
