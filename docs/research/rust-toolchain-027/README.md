# 027 — Rust toolchains through real rustup

This **real-manager, isolated experiment verifies a new method kind**, not a
complete toolchain-drift guarantee. It was executed against rustup 1.29.3 and
public static.rust-lang.org. The only download is one disposable toolchain
inside the probe's own `RUSTUP_HOME`.

## Run

With a Go 1.27+ build of depengine and rustup available at `/usr/bin/rustup`:

```sh
go build -o /tmp/depengine-rust-027 .
python3 -B docs/research/rust-toolchain-027/probe.py \
  --binary /tmp/depengine-rust-027 \
  --out /tmp/depengine-rust-027-run
```

The output directory **must not exist**. The probe creates its own `HOME`,
`XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME`, `RUSTUP_HOME` and
`CARGO_HOME`, plus a logging `rustup` wrapper placed first on `PATH`. It records
the host's `rustup toolchain list` before and after and asserts it is unchanged.

## What the 29 checks mean

1. `validate` accepts `pkg = "1.83.0"` with `profile = "minimal"`.
2. `install` succeeds, reports `rust`, and invokes exactly
   `rustup toolchain install 1.83.0 --no-self-update --profile minimal` once;
   the toolchain appears in the isolated `RUSTUP_HOME`.
3. A second `install` reports `already installed` and does not invoke
   `rustup toolchain install` again.
4. `check rust --live` is satisfied; `why rust` names the `rustup` method and the
   declared selector.
5. `nightly` and `nightly-2026-11-08` are **not** satisfied by the installed
   `1.83.0` toolchain, so a selector never matches a different toolchain.
6. Changing `profile` alone leaves the target `already installed` and performs
   no reinstall: `profile` is install-time only, not an observed field.
7. `rustup = true` and an unsupported `profile = "tiny"` are rejected by
   validation before any mutation.
8. On a second clean isolated host, `install --dry-run` exits 0, names the
   method, invokes no toolchain install, and leaves `RUSTUP_HOME` empty.
9. `remove rust` uninstalls exactly `1.83.0`; the toolchain is absent afterwards
   and a repeated `remove` performs no second uninstall.
10. The host's own toolchain list is byte-identical before and after.

## Scope and limits

`pkg` is the managed identity: observation matches that selector plus an
optional host-triple suffix, so a dated nightly never satisfies a bare
`nightly`. Channels remain mutable and are not locked; use an exact release
selector for reproducibility. Toolchain **components** and **targets** are not
modeled or observed, so declaring a toolchain is not a claim that they match,
and `rustup target add` / `rustup component add` are not managed. A distro
`rust` package and a rustup toolchain are separate roots and are not treated as
one owned resource. The probe does not exercise elevation (rustup is
user-scoped), ADR-010 cross-state ownership, or concurrent depengine runs.
