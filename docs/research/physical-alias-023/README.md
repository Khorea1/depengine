# 023 — Real npm collision between two logical tool names

This is a real-manager, single-host safety regression. It starts a loopback
npm registry, packs `depengine-alias-023@1.2.3` locally and uses an isolated
npm global prefix. Both schema tools (`primary` and `alias`) point to the
**same npm package**; unlike 020, this intentionally collides at the package
identity level. `primary` is depengine-managed, `alias` is observed-only.

Run from the repository root, with Go available:

```sh
go build -o /tmp/depengine-alias-023 .
python3 -B docs/research/physical-alias-023/probe.py \
  --binary /tmp/depengine-alias-023 \
  --out /tmp/depengine-alias-023-unique-run
```

`--out` must not already exist. The probe persists normalized `observed.json`
plus private local package/cache/state evidence. It uses only local loopback
HTTP and shadows common native package-manager commands in PATH, asserting
those guards are never invoked. It does not intercept absolute executable
paths or prove safety against all package-manager methods. Use a disposable
host or review the script before running it elsewhere.

The 022 baseline **fails** the new regression: `remove primary` succeeds even
though `alias` is tracked for the same physical npm package; the package is
then removed out from under `alias`. Delivery 023 instead refuses the removal
and its dry-run, retaining both records and the physical package. After an
operator explicitly executes `forget alias` (which only drops metadata),
`remove primary` succeeds normally and clears the remaining installation.

The `kind + pkg` comparison in 023 is a conservative *declared collision hint*.
It does not resolve aliases across different methods, distinct package names
that install the same binaries, package-manager-specific prefixes, incomplete
legacy metadata, or concurrent changes made outside the tracked state. A
match blocks destructive operations; a mismatch does not prove disjointness.
