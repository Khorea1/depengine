# Delivery 030 — Best-effort cross-state removal refusal

**Date:** 2026-11-23 (America/Recife).
**Scope:** per-user host registry of tracked resources, consulted by removal.
No adapter, schema or state-version change.

## Why

Delivery 024 reproduced a destructive gap with real npm: two independent
`XDG_STATE_HOME` roots shared one npm prefix, and state A's `remove` deleted a
package state B still tracked. The per-user host mutation lock serializes
concurrent runs but cannot see the other root's claims, and neither root can
read the other's state file. ADR-010 required a durable host-level protocol,
with an explicit rule for abandoned entries and real two-root evidence, before
any enforcement.

## What changed

`internal/state/hostregistry.go` publishes a small per-user index at
`$XDG_CONFIG_HOME/depengine/host-roots.json` (mode 0600, atomic replace). It is
written outside the state root so independent `XDG_STATE_HOME` roots see it,
and it is durable across reboots. A legacy temp-backed registry is read as a
fallback until the new file exists.

- Each entry is keyed by the canonical state file path and lists the schema
  path and `kind`/`package` of every tracked tool, with an `observed_only` flag.
- Writes happen after a successful state save in install/upgrade, remove,
  forget and undo — always while the CLI holds the host mutation lock — and are
  advisory: a write failure is logged, never fatal.
- On write, entries whose state file no longer exists are dropped.
- On removal, `crossStateRemovalBlocker` asks `ConflictingHostRoot` for another
  root that declares the same kind and package. An entry is trusted only when
  the named state file still loads and still contains the resource. A missing
  file is an abandoned entry; an unreadable registry yields a warning and no
  refusal, because the registry is coordination evidence, not ownership.

A refusal happens before dry-run planning and before any adapter runs, and names
the other state root and its schema so the operator can resolve it there.

## Evidence

- [Real npm two-root probe](cross-state-refusal-030/README.md): **32/32 checks**.
  A's dry-run and real removal are refused while B tracks the package; the
  package survives; B's explicit `forget` releases it; A's removal then
  succeeds; the delivery-023 shared-state control still refuses; no system
  manager is invoked.
- Hermetic tests: `internal/state/hostregistry_test.go` (live conflict,
  unrelated package, released conflict, abandoned entry, corrupt registry) and
  `internal/app/remove_ownership_test.go` (refusal with named root and intact
  state).
- Test processes now isolate `TMPDIR` in `TestMain` (propagated to helper child
  processes) so packages cannot observe each other's published roots.

## Limits

The registry is per OS user and per `XDG_CONFIG_HOME`. Roots configured with a
different config home, another user or an external package-manager action are
invisible, and a removal may proceed. Registry loss or corruption is never
reported as disjointness, but it does remove the refusal. Cross-kind overlap is still `unknown` (matching only
compares declared `kind` plus `package`), external package-manager actions are
outside it, and library callers that bypass the host mutation lock are not
coordinated. Delivery 024 remains the historical reproduction; 030 is the
mitigation for the live-roots case, not a durable claim ledger.
