# Global installation claims: planning foundation (dep-vd0)

## Scope of this change

This delivery adds **only** a pure, deterministic-input planning primitive in
`internal/state/claims.go`. It does **not** migrate state v5, persist any
claims, grant resource ownership, or change install/remove/upgrade/undo.
Existing global conflicts are **not yet blocked** in the live CLI.

## Why this is a separate stage

`State.SchemaPath` is the last schema to write the host-wide state, **not**
per-tool ownership. Treating it as an owner would falsely block project A
whenever project B had installed an unrelated tool. Similarly, logical names
`rust` and `rustup` are neither proof of conflict nor proof of independence.

A claim needs evidence that a particular physical resource or exclusive
capability is involved. `ClaimResource` is the tuple `(scope, kind, identity)`;
`InstallationClaim` carries `(schema, tool, concrete target, resources)`.
Callers must normalize and verify these values with adapter observations:

- **scope:** actual namespace (host, container, user/system where relevant), not
  an arbitrary project name chosen to evade collision checks;
- **kind / identity:** a package identity owned by the real package manager,
  canonical filesystem destination, or an exclusive command namespace when
  its uniqueness can be established;
- **target:** a concrete resolved fingerprint that distinguishes distinct
  methods, versions and artifacts, not `latest`, a generic schema hash or a
  bare executable name.

The planner rejects missing or duplicate resource evidence. It returns
`create`, `unchanged`, `share`, or `transition`; collisions with incompatible
claims, partially overlapping resource sets, or unassigned legacy resources
are errors. A transition result is **not** authorization to remove anything.

This permits a hypothetical `rust` from A and `rustup` from B to coexist when
independent real paths/packages are proven, but rejects them when the same
verified physical destination is required with incompatible targets.

## Validation

Tests cover same logical names requesting different targets, distinct logical
names sharing a resource, confirmed sharing, independent resources, legacy
unassigned collisions, transitions under sharing, and insufficient evidence.
There are no real-host adapter operations in these tests.

Go benchmark (one Xeon 8573C VM, benchtime=250ms, 2026-11-18):

| Claims | Time per proposed claim | Heap bytes/op | Allocs/op |
| ---: | ---: | ---: | ---: |
| 1 | 687.5 ns | 1,056 | 4 |
| 10 | 4,000 ns | 5,808 | 22 |
| 100 | 39,073 ns | 53,328 | 202 |

This is linear scanning with allocation proportional to stored claims. It is
reasonable for an initial 100-schema test, **not** yet a performance contract.
When integrating persistence, an index keyed by resource tuple should avoid
revalidating/building a map for every claim on every request.

## Required before integration

1. Define a trusted evidence protocol for adapters' physical identities and
   explicitly represent indeterminate inventories. The model must never infer
   physical ownership from an executable name or a passed checksum alone.
2. Specify the host-local ledger format and migration. Existing state v5
   entries must be **legacy unassigned**; `SchemaPath` must not be backfilled
   as their claimant. Pin/lock v2 is not a host ownership grant.
3. Serialize observe → plan → mutate → verify → persist against the same
   physical resource across processes and define lock ordering with the
   current per-schema lockfile transaction. A pure planner cannot close TOCTOU.
4. Integrate install/replacement and remove/undo only after transactional
   persistence and recovery semantics are defined. Releasing a claim does not
   imply physical ownership or permission to uninstall.
5. Reproduce the live multi-schema failure with real adapter observations
   under temporary directories, then prove a blocked transition has **no**
   observable host mutation.

Do not mark dep-vd0 or dep-xfg resolved based on this foundation alone.
