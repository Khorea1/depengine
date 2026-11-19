# ADR-010 / dep-vd0: host file-slot alias probe

Date: 2026-11-19. Scope: optional filesystem evidence, no runtime enforcement.

## Finding

Comparing two prospective target keys by string misses positive filesystem
alias evidence: different paths can reach the same parent directory through
symlinks or bind mounts, and distinct regular-file paths can be hardlinks to
one inode. A different textual key is **not** a proof of physical separation.

## Change

`internal/hostresource.CompareHostFileSlots` reads existing parent-directory
and file metadata for two `plan.ProspectiveTarget` values limited to
`host-filesystem`/`file-slot`. It returns `same` only on positive evidence:
same parent filesystem object and final basename, or same existing regular
file identity. A verified missing destination is supported when the parent
exists; the final slot itself need not exist. All other cases are `unknown`,
never `disjoint`.

`internal/plan.CompareProspectiveTargets` remains pure and host-independent.
The new probe is a separate optional diagnostic; the executor, batch path,
claims planner and `AdapterV2` are not changed. No state or lock migration.

## Limits

The probe is not a secure filesystem sandbox or a proof of exhaustive effects.
`os.SameFile` is a snapshot; it cannot prevent changes made by other processes
between observation and mutation. It deliberately rejects final symlinks and
non-regular files as ambiguous. Filesystem identities may not reveal effects
through external managers, hooks, containers, network namespaces or processes.
Bind mounts have not been exercised with a privileged integration fixture.
A distinct inode/path must remain `unknown`: it is *not* `disjoint`.

## Validation

- Unit tests exercise same targets, symlinked parent paths, hardlinks, absent
  file slots, different files, missing/broken paths, unsupported kinds and
  scopes; tests compare both argument orders.
- No host mutation is performed by the probe; tests create only temporary
  fixtures and never install a tool.

## Next step

Define the evidence authority and lifetime for namespace separation, including
host identity, container/mount namespace isolation, package-manager database
boundaries and permitted side effects, before introducing a `disjoint` result
or a persistent claim. Revalidation under a host transaction remains mandatory.
