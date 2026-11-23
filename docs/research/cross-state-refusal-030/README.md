# 030 — Cross-state removal refusal with real npm

This experiment verifies that a removal from one depengine state root is refused
while another independent state root still tracks the same physical package. It
uses real npm, a loopback registry and a disposable prefix; it downloads nothing
from the public network and touches no host manager.

## Run

With a Go build of depengine and npm available:

```sh
go build -o /tmp/depengine-030 .
python3 -B docs/research/cross-state-refusal-030/probe.py \
  --binary /tmp/depengine-030 \
  --out /tmp/depengine-030-run
```

The output directory **must not exist**. The probe creates its own `HOME`,
`XDG_CONFIG_HOME`, two `XDG_STATE_HOME` roots, `XDG_CACHE_HOME`, `TMPDIR`,
npm prefix/cache and shadows system package managers, asserting none is called.
`XDG_CONFIG_HOME` is what isolates the durable host registry between runs.

## Checks (32/32)

1. State A installs `depengine-cross-state-030@1.2.3` and owns it; A publishes
   the package in the host registry.
2. State B observes the same package and records it as `observed_only`; B
   publishes it too.
3. `remove primary --dry-run` from A now exits 1 and leaves npm untouched.
4. `remove primary` from A exits 1, the package stays installed, and A keeps its
   record.
5. `forget alias` in B exits 0 and removes B's registry entry.
6. `remove primary` from A now succeeds and the package is gone.
7. The shared-state control still refuses through delivery 023 before `forget`.
8. No shadowed system package manager is invoked.

## Scope and limits

The registry is **best-effort coordination**, not ownership. Its entries are
trusted only after the state file they name still loads and still contains the
resource; missing state files are abandoned entries and cannot authorize a
refusal. It lives in the per-user configuration directory
(`$XDG_CONFIG_HOME/depengine/host-roots.json`, mode 0600), so it survives a
reboot; roots configured with different `XDG_CONFIG_HOME` values, other OS users
or external package-manager operations remain invisible. Reads and writes assume
the per-user host mutation lock held by the CLI; library callers that bypass the
lock are not protected. Unreadable registry files produce a warning and no
refusal, and never prove the roots are disjoint.
