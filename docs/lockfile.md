# Lockfile and reproducible installs

`depengine.lock` records how depengine resolved each tool so another machine
can replay the same choices. It is optional for a normal install; frozen
installs and offline bundles need it.

```sh
depengine update                      # resolve and write the lock
depengine install --frozen-lockfile   # replay it; fail on drift
```

## Commands

| Command | Lock behavior |
|---|---|
| `update` | The only writer. Writes a complete v2 lock, or fails and leaves the existing lock unchanged. |
| `update --repin` | Rebinds intent metadata to the current declaration, keeping every pin byte-identical. Resolves nothing; refuses drift it cannot prove compatible. Requires a v2 lock. |
| `install` | Never writes the lock. Without one, it runs the current policy and creates no shared pins. |
| `install --frozen-lockfile` | Replays pinned plans. Rejects drift from schema intent or resolved identity, and never re-resolves mutable selectors to fill gaps. |
| `upgrade` (deprecated) | Replays pinned plans for outdated tracked tools. |

Locking details:

- `update` fails rather than write a partial lock when a tool has neither an
  immutable identity nor a delegated entry. Delegated entries replay the
  declared method but do not pin a version.
- `update --profile` needs a readable v2 lock and exits 2 without one. It
  carries omitted pins forward only when their recorded retention proof
  matches the current effective declaration, target and lock identity. If the
  proof is absent or stale, run a whole-schema update. Use separate lock paths
  for targets that need different projections.
- v1 locks stay readable and applicable. A whole-schema `update` rewrites them
  as v2; an existing v2 lock is never downgraded.
- Catalog recipes are pinned by content digest.
- `update --repin` is the assisted-acceptance path for declaration changes
  that do not change the resolved identity (a recipe edit, a fallback added
  behind the selected candidate, a method relabel). It rebinds
  `methods_hash`, `source_hash`, `recipe_digest` and retention proofs after
  proving statically that the declaration still selects the pinned candidate
  and states no literal contradicting the pin; it never re-resolves mutable
  selectors, so pins cannot move as a side effect. Coverage changes, target
  drift and contradicting literals refuse the whole operation and leave the
  lock untouched — run a full `update` for those. Lock v1 is never repinned.
  Design: [ADR-011](design/adr-011-repin.md).
- Exact package versions do not lock transitive dependency graphs.

Format versions: [compatibility](compatibility.md). Per-method coverage and
limits: [support boundaries](support-boundary.md#reproducibility).

## Lock path

The lock name follows the schema filename: `schema.toml` uses `depengine.lock`,
`desktop.toml` uses `desktop.toml.lock`. Every command that reads or writes a
lock uses the same default; `--lock <path>` overrides it. Use a separate
`--lock` per optional-dependency selection when sharing locks.

When renaming a schema, move its lock to the matching name, or regenerate it
with `depengine update --schema <file>`. Frozen installs do not fall back to a
neighboring lock. Rename a legacy `depengine.lock` only when you know which
schema produced it.

## Concurrency

`update` and non-dry-run `install` on the same lock path are serialized by an
OS file lock held on a sidecar, `.<lockfile-name>.depengine-txn`, next to the
lock. Leave it in place (add `.*.depengine-txn` to `.gitignore`). A crash
releases the lock. Different lock paths are independent.

## Dry run

`depengine install --dry-run` plans without running adapters or hooks, and
writes no state, lock, package-source changes or cache entries. It may still
run read-only probes and resolve over the network.

## Offline artifact bundles (deprecated)

A bundle carries the payloads of locked HTTP/GitHub artifacts that have a
literal `sha256:<hex>` checksum.

```sh
depengine update
depengine bundle export --lock depengine.lock --output ./depengine-bundle   # output must not exist
depengine install --frozen-lockfile --bundle ./depengine-bundle              # on the target machine
```

Export needs a readable v2 lock and fails on artifacts without a fixed
checksum or with signatures. Install checks bundle identities and checksums
against the lock before executing. The schema and lock are still required. A
bundle covers artifact bytes only; package managers may still use the network.
Exact limits: [support boundaries](support-boundary.md#offline-artifact-bundles).
Deprecation policy: [compatibility](compatibility.md#command-deprecations).
