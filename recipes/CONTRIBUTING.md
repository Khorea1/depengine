# Authoring, auditing and distributing recipes

Recipe catalogs are **directories of standalone TOML files**, not a service.
This contract applies to this repository's official library and to independent
community Git repositories; a community registry is not required. Publishers
maintain their own Git history and review process. depengine does not assign
publisher identities or certify third-party catalogs.

The [scope decision](../docs/research/2026-11-29-product-scope-050.md) freezes
expansion of the official catalog. Maintain the existing recipes; new recipes
and new download matrices require an explicit scope review. Prefer existing
manager metadata, and review trust, version, observation and removal contracts
before converting any existing method. Independent catalogs are not restricted
by this project maintenance decision.

## Create and maintain

1. Start from an existing recipe of the same method family (for example
   [`black.toml`](black.toml) for pipx/uv or [`fd.toml`](fd.toml) for native/Cargo).
   Name the new file `<tool>.toml` using the portable catalog-name rules.
2. Set `recipe_version = 1`, declare exactly one `[packages.<tool>]`, and keep
   methods declarative. Confirm each named manager/package really publishes
   that tool; prefer narrow `when` conditions over unsupported platforms.
3. For a downloaded artifact, pin an explicit release and a verified literal
   checksum for **each** platform distribution. Never copy a checksum from
   another asset, use a dummy checksum, or assume the latest release is stable.
4. Do not include commands, hooks, secret references, machine-specific paths,
   or project-specific `requires`. Keep privileged or executable setup in the
   operator's project schema or personal manifest, not shared recipes.
5. When maintaining an existing file, review changes to the declared methods,
   origins, release selectors, checksums and platform coverage. Recalculate
   the canonical digest and describe compatibility changes for consumers.

### Aqua-backed recipes via mise

For a CLI distributed by the [Aqua registry](https://github.com/aquaproj/aqua-registry),
prefer delegating release-asset/platform selection to the existing mise `aqua`
backend when that matches the project's security requirements. This avoids
maintaining a parallel matrix of hard-coded URLs and checksums:

```sh
# Works offline, prints a declarative recipe for review:
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --version v14.1.1
# Consult mise's current registry, resolve one concrete version and write a new recipe:
depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --latest --output recipes/ripgrep.toml
# Periodically inspect updates; no recipe is modified:
depengine catalog check-updates --catalog "$(pwd)/recipes" --json
```

`--latest` requires mise (and possibly network); pass `--version` to scaffold
offline. `catalog new` does not verify that the publisher or package exists,
that a platform is supported, or that an install works. It never overwrites a
file: generate to stdout, review, then merge desired changes yourself. Run the
normal static audit and preview before contributing. `check-updates` reports
exact-string differences from `mise latest`; it does not infer semver equality,
mutate catalogs, or upgrade tools. Query failures are reported as unknown.

**Trust boundary:** depengine does not parse or authenticate the Aqua registry
or reproduce its checksum/signature logic. It delegates those operations to
mise, according to the installed mise version, registry selection and
verification settings. An exact `version` and recipe digest do **not** lock
Aqua registry content, downloaded bytes or dependencies in `depengine.lock`.
Do not claim a frozen, verified artifact without separate evidence. Avoid
silently replacing checksum-pinned HTTP methods with an Aqua method during
curation; review the changed trust policy and platform coverage explicitly.

## Audit before submitting or using

Run from a checkout of **any** recipe repository (official or independent):

```sh
depengine catalog audit --catalog "$(pwd)/recipes"
depengine catalog audit --catalog "$(pwd)/recipes" --json
# Review one recipe, including declared origin and integrity warnings:
depengine import recipes/fd.toml --dry-run --json
```

For a repository whose top-level directory is the catalog, pass `--catalog
"$(pwd)"` instead. `audit` checks **every** `*.toml` file, including ones
shadowed by earlier roots. It reports malformed entries, filename/declared-name
mismatches, non-regular files, case-insensitive name collisions, unsafe fields,
and missing download checksums. It reports canonical digests, method candidates,
declared origins and warnings in JSON. Exit code **2** means at least one recipe
failed or the catalog could not be read. `catalog list` instead reports the
**effective** (first-wins) names for consumers.

The audit is offline and read-only. Passing it does **not** prove the package
exists, that URLs still work, that publisher identity is authentic, that a
checksum was independently obtained, or that installation will succeed on a
particular host. `sha256:auto` may pass with a trust-on-first-use warning; the
**official** library requires verified literal checksums instead.

Official contributions should update `recipes/README.md` when adding a new
recipe or changing method coverage. The repository CI runs catalog audit, and
its Go tests check policy and parity with the binary-embedded recipes. A
contribution should describe upstream sources, platform tests actually run,
checksum verification, and any platform coverage not yet tested. Do not claim
host verification from an offline audit.

Independent publishers can run the same CLI command in their own CI. No
project-controlled naming reservation, account registration, or central index
is necessary for publishing an independent Git repository.

## Distribute and adopt

Publish a Git repository containing a `recipes/` folder (or a catalog at its
root). Give consumers an immutable **full commit SHA** (and a signed release
or another independently authenticated channel where available). Consumers
review its contents before opting in:

```sh
# Run in a checked-out, separately obtained recipe repository at a vetted commit.
git checkout --detach <full-commit-sha>
depengine catalog audit --catalog "$(pwd)/recipes"
depengine import recipes/fd.toml --dry-run --json
# Use the digest published over a separately trusted channel:
depengine import recipes/fd.toml --expected-digest sha256:<64-lowercase-hex>
```

Alternatively, run project commands with `--catalog <absolute-recipe-dir>`
without copying recipes. Both paths are **explicit**; neither automatically
fetches remote code, tracks upstream changes, or installs every recipe in a
repository. Catalog root order controls precedence. The full Git commit SHA
identifies content in one repository; it does not authenticate who published
it. A recipe digest verifies canonical TOML content, not its author or the
safety of remote artifacts. Obtain the digest from an independent trusted
channel when protecting against source substitution.

When updating a source checkout or imported recipe, review diffs and rerun the
audit. A project's lock v2 pins recipe content and `--frozen-lockfile`
rejects unexpected changes; adopt updates deliberately with whole-schema
`depengine update` after reviewing them.

## Review and trust boundaries

Maintainers of the official library review and merge recipes on the project
repository. Independent communities own their repositories, reviews, licensing,
and release policies. A future community index should only *discover* catalogs;
it must not silently grant trust, override local roots, bypass explicit imports,
or modify frozen locks. Avoid implementing a central registry until real
publishers and consumers establish interoperability requirements.
