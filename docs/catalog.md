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

For a restricted offline Aqua conversion, `depengine catalog aqua-preview` reads
one local registry YAML file and prints a recipe; it never imports or installs
it. It currently accepts only explicit GitHub release `.tgz` entries for
linux/amd64 with explicit archive entrypoints and supported SHA-256 checksum
metadata. Unrecognized fields, overrides, attestations and unsupported YAML
constructs are rejected.

```sh
depengine catalog aqua-preview NAME --input registry.yaml \
  --source-sha256 INPUT_SHA256 --revision REGISTRY_COMMIT \
  --version RELEASE_TAG --artifact-sha256 ARTIFACT_SHA256 > NAME.toml
depengine import NAME.toml --dry-run
```

The input digest checks bytes against the value supplied by the operator; it
does **not** establish that those bytes belong to the asserted registry commit.
The literal artifact digest is also operator-supplied and does not authenticate
the publisher. The generated recipe enforces it even when Aqua's checksum is
disabled, uses a direct GitHub release URL rather than Aqua's resolver, and
sets user scope. It covers only one platform and does not use Aqua's checksum
sidecar. The generated `method_only = ["http"]` excludes native and all other
fallback methods unless you deliberately change the recipe; it does not
preserve Aqua or depengine fallback policy. Independently verify the source,
release, digest and entrypoints before importing. Unsupported Aqua metadata
must not be discarded to force a conversion.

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
