# Delivery 027 — A first-class Rust toolchain method

**Date:** 2026-11-23 (America/Recife).
**Scope:** new `rustup` method kind, its adapter, contract coverage, docs, and a
real isolated rustup probe. No lock or component/target support.

## Why

Rust could only be declared as `cargo` (crates) or as a distro/native package.
Neither manages the actual compiler toolchain: a project that needs
`nightly-2026-11-08`, an exact `1.83.0`, or a `minimal` profile had no declared
way to get it, and `native rust` may install a different compiler than `cargo`
will build with. [Probe 027](rust-toolchain-027/README.md) adds `rustup` as the
toolchain method, separate from `cargo`.

## Contract

`rustup` takes `pkg` as the toolchain selector — `stable`, `beta`, `nightly`, a
dated nightly (`nightly-2026-11-08`), or an exact release (`1.83.0`) — and an
optional `profile` (`minimal`, `default`, `complete`, `EffectExecute`).

- `DefaultOrder` is 0 so a tool name never silently becomes a toolchain name.
- `AllowString` lets `rustup = "stable"` work; there is **no** `AllowTrue`
  because a bare `rustup = true` has no selector.
- `CanRemove` is true: the toolchain is the managed identity, so removal
  uninstalls exactly the declared selector.
- Installation pins `--no-self-update`, so installing a toolchain never mutates
  the rustup binary as a side effect.

Observation matches the selector exactly, or the selector plus a host-triple
suffix that starts with a letter, has at least two hyphens, and contains an OS
token. That distinction is load-bearing: a bare `nightly` must not be satisfied
by `nightly-2026-11-08-<triple>`. A failed probe is `PresenceUnknown` with an
error (never absence); an empty list or a complete list without the selector is
`PresenceAbsent`.

## Evidence

[Probe 027](rust-toolchain-027/README.md) ran **29/29 checks** against real
rustup 1.29.3 with isolated `HOME`, `XDG_*`, `RUSTUP_HOME` and `CARGO_HOME`:
selectors and profiles reach the command line, a second install is a no-op,
`nightly` is not satisfied by `1.83.0`, `profile` changes do not reinstall,
invalid declarations fail validation, dry-run downloads nothing, removal
uninstalls exactly that toolchain, and the host's toolchains are unchanged.

Hermetic tests in `internal/ecosystem/rustup_test.go` cover the argument,
selector-matching and failure paths without network. `internal/contracttest`
registers execute coverage for `rustup.pkg`/`rustup.profile` and verify coverage
for `rustup.pkg`.

## Deliberate non-goals

- **Components and targets.** `rustup component list` / `rustup target list`
  report availability, not the installed set for the selected toolchain, so
  drift is not verifiable yet. Declaring them would be false evidence, so they
  stay out of the contract until an observation path is designed and tested.
- **Lock pinning.** `stable`, `beta` and `nightly` are mutable channels; the
  lock records no resolved release. An exact release selector is already the
  immutable form.
- **Ownership across roots.** A distro `rust` package and a rustup toolchain can
  coexist; ADR-010 coordination is unchanged and still gated.

## Freeze note

The roadmap keeps a new-feature freeze until ADR-010 and version obligations are
verified. This delivery is a recorded exception for Rust toolchains, requested
directly by the operator, not a general backend expansion; the freeze otherwise
stands.
