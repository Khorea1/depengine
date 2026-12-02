# Schema, manifest and catalog

depengine builds each tool's install candidates from up to three layers.

| Layer | Location | Table | Commit it? |
|---|---|---|---|
| Project schema | `schema.toml` | `[tools]` | Yes |
| Personal manifest | `~/.config/depengine/manifest.toml` | `[packages]` | No |
| Catalog recipes | `<config dir>/depengine/catalog/<name>.toml` | `[packages]`, `recipe_version = 1` | No |

Config dirs: `$XDG_CONFIG_HOME` on Linux, `~/Library/Application Support` on
macOS, `%AppData%` on Windows.

## Precedence

1. The project schema wins on any conflicting field.
2. The personal manifest overrides catalog recipes.
3. Catalog recipes fill in what the others leave unset.

Tools declared only in the manifest are ignored unless the manifest sets
`[manifest] allow_new_tools = true`. A catalog recipe declares exactly one
package, and is consulted only for tools the project declares and their
transitive `requires`.

Field-level merge behavior:
[manifest merge rules](schema-reference.md#manifest-merge-rules),
[catalog recipes](schema-reference.md#catalog-recipes).

## Catalog roots

| Control | Effect |
|---|---|
| default | The platform catalog directory above, plus the embedded `golang` recipe |
| `--catalog <dir>` (repeatable), `DEPENGINE_CATALOG` | Replace the filesystem roots; the embedded recipe still applies |
| `--no-catalog` | Disable both |

The Git-versioned [`recipes/`](../recipes/) library is opt-in: import a recipe
or pass the directory with `--catalog`.

```sh
depengine import recipes/nvim.toml --dry-run   # preview, then drop --dry-run
depengine validate --catalog "$(pwd)/recipes"
```

`import` validates before writing. Recipes are declarative: hooks, command
fields and secret references are rejected, and downloaded artifacts need a
checksum. Rules and trust model: [security](security.md#catalog-imports).

## Lock interaction

The lock records each catalog recipe's content digest. A frozen install fails
when the digest is missing or changed. See [lockfile](lockfile.md).

## Where to go next

| Task | Document |
|---|---|
| Browse, import and use recipes | [recipes/README.md](../recipes/README.md) |
| Write, audit and distribute recipes | [recipes/CONTRIBUTING.md](../recipes/CONTRIBUTING.md) |
| Optional dependencies | [schema reference](schema-reference.md#optional-dependencies) |
| Manage the depengine binary | [installation](installation.md#update) |
