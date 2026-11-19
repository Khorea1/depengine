# Manager-state namespace alias probe (ADR-010 Phase 2)

Date: 2026-11-19. Tracking: `dep-vd0`. Scope: diagnostic only.

## Observed boundary

`internal/plan.ProspectiveTarget` holds partial `Scope`, `Kind`, `Identity`
strings, and `internal/hostresource/overlap.go` can prove positive file-slot
collisions. No adapter currently provides a complete manager-state namespace,
confinement guarantee or full filesystem write-set. The v5 state format cannot
prove which project owns a manager-managed package.

## Addition

`internal/hostresource/manager_state.go` accepts only a `host-filesystem` /
`manager-state-root` target naming an existing **absolute** file or directory.
Its read-only probe uses `os.Stat` / `os.SameFile` to detect positive aliases:
manager database files via hardlinks and directories via symlinks (or other
filesystem aliases detectable to the current process). The negative result
is always `unknown`, never `disjoint`.

## Safety and limitations

- Equality is only of the probed object at one instant, not a complete manager
  namespace or a certified write-set. Manager scripts may mutate outside it.
- Distinct roots, different users/containers, and different target kinds do
  not prove independence. Missing or inaccessible state paths remain unknown.
- Paths must come from trusted adapter-specific inventory in future; the
  prototype has **no** adapter producer and no executor consumer.
- A host process cannot attest to unrelated container mount namespaces solely
  from an observed pathname. No automatic claims, ownership, or cleanup.
- Tests are temporary filesystem fixtures, not live RPM/dpkg/pacman database
  probes or bind-mount integration tests.

## Follow-ups

1. Specify adapter-specific manager DB roots, runtime scope and provenance;
   a string supplied by an untrusted recipe is not evidence.
2. Determine how manager DB roots relate to package-level claims and shared
   host paths; cross-kind overlap must remain unknown until supported.
3. Require transaction-scoped revalidation, then native manager + container
   integration and fault-injection tests before any admission change.
