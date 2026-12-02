# Writing, auditing and distributing recipes

A catalog is a directory of standalone TOML files in a Git repository. The
official library in this repository and independent community repositories
follow the same format and the same offline audit. Each publisher owns its
history and review process.

Maintenance of the official library only: new recipes and new download
matrices need a [scope review](../docs/research/2026-11-29-product-scope-050.md).
Prefer manager metadata that already exists, and review the trust, version,
observation and removal contracts before converting an existing method.
Independent catalogs are not bound by this.

Using recipes: [README.md](README.md). Layer model:
[docs/catalog.md](../docs/catalog.md).

## Write a recipe

1. Start from a recipe of the same method family: [`black.toml`](black.toml)
   (pipx/uv) or [`fd.toml`](fd.toml) (native/Cargo). Name the file `<tool>.toml`.
2. Set `recipe_version = 1` and declare exactly one `[packages.<tool>]`. Confirm
   each manager really publishes the tool, and use narrow `when` conditions.
3. For a downloaded artifact, pin an explicit release and a verified literal
   checksum for **each** platform distribution. Take each checksum from its own
   asset.
4. Keep the recipe declarative: no commands, hooks, secret references,
   machine-specific paths or project-specific `requires`. Privileged or
   executable setup belongs in the project schema or personal manifest.
5. When changing an existing recipe, review the methods, origins, release
   selectors, checksums and platform coverage, and describe compatibility
   changes for consumers. The canonical digest changes with the content.

### Scaffold with `catalog new`

`catalog new` prints a recipe for review. It never overwrites a file and does
not check that the package exists or installs; use `--output <new file>` to
write after review.

From explicit package identifiers (ordered, not discovered; native managers
get a host-family gate; ambiguous sources are rejected):

```sh
depengine catalog new fd --description "Fast file finder" \
  --from pacman:fd --from apt:fd-find --from cargo:fd-find
```

From the [Aqua registry](https://github.com/aquaproj/aqua-registry), delegating
asset and platform selection to mise's `aqua` backend (installing needs `mise`):

```sh
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --version v14.1.1   # offline
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --latest --output recipes/ripgrep.toml
depengine catalog check-updates --catalog "$(pwd)/recipes" --json                # modifies nothing
```

`--version` and `--latest` apply to Aqua only; `--latest` and `check-updates`
query mise and may use the network. `check-updates` compares exact strings with
`mise latest` and reports query failures as unknown. Complex methods, existing
recipes and platform-specific variants are curated by hand.

The generated recipe selects `asdf` with `backend = "aqua"` and runs
`mise install`, not `mise use -g`; activate the tool with mise's own project
configuration or `mise exec`.

**Trust boundary.** mise owns artifact discovery and any checksum or signature
verification its registry entry enables. An exact `version` and the recipe
digest do not lock the registry content, the downloaded bytes, dependencies or
the verification policy in `depengine.lock`. When curating, review the changed
trust policy and platform coverage before replacing a checksum-pinned HTTP
method with an Aqua method. See [support boundaries](../docs/support-boundary.md).

Check a scaffold on each machine with `depengine why --all --json` and
`depengine validate --check-env`, using the intended schema and catalog.

## Audit

Run from a checkout of any recipe repository:

```sh
depengine catalog audit --catalog "$(pwd)/recipes"          # add --json for a report
depengine import recipes/fd.toml --dry-run --json           # one recipe: origins, integrity warnings
```

For a repository whose top level is the catalog, pass `--catalog "$(pwd)"`.

`audit` is offline and read-only. It checks every `*.toml`, including files
shadowed by earlier roots, for malformed entries, filename/declared-name
mismatches, non-regular files, case-insensitive name collisions, unsafe
fields and missing download checksums. JSON output adds canonical digests,
candidates, declared origins and warnings. Exit code 2 means a recipe failed or
the catalog was unreadable. `catalog list` shows the effective (first-wins)
names instead.

A passing audit does not show that the package exists, the URLs work or the
install succeeds on a given host. `sha256:auto` passes with a trust-on-first-use
warning; the official library requires literal checksums.

Official contributions update [README.md](README.md) when they add a recipe or
change method coverage. CI runs the audit and Go tests for policy and parity
with the embedded recipes. Describe the upstream sources, the platform tests
you ran, how checksums were verified and which platforms were not tested.

## Distribute and adopt

Publish a Git repository with a `recipes/` folder (or a catalog at its root).
Give consumers an immutable full commit SHA, plus a signed release or another
independently authenticated channel when available. Consumers review before
opting in:

```sh
git checkout --detach <full-commit-sha>
depengine catalog audit --catalog "$(pwd)/recipes"
depengine import recipes/fd.toml --dry-run --json
depengine import recipes/fd.toml --expected-digest sha256:<64-lowercase-hex>   # digest from a trusted channel
```

Or run project commands with `--catalog <absolute-recipe-dir>` without copying
files. Both paths are explicit: nothing is fetched remotely, tracked upstream
or installed wholesale, and root order sets precedence. A commit SHA identifies
content, and a digest verifies canonical TOML content; neither authenticates the
publisher or vouches for the artifacts a recipe downloads.

After updating a checkout or imported recipe, review the diff and rerun the
audit. Lock v2 pins recipe content and `--frozen-lockfile` rejects unexpected
changes; adopt reviewed updates with a whole-schema `depengine update`.
