# 015 regression evidence

The normalized `observed.json` was produced with the actual depengine binary
and the **existing** 010 fake-manager harness. The stubs run in isolated
HOME/XDG/PATH directories and never install host packages.

From the repository root, with the pinned Go toolchain and vendored modules:

```sh
go build -o /tmp/depengine-015 .
python3 docs/research/viability-010/demo.py \
  /tmp/depengine-015 /tmp/depengine-015-evidence \
  --cases tracked unavailable failure-before failure-after
```

The output directory must not exist. Compare
`/tmp/depengine-015-evidence/observed.json` with this fixture. The
pre-entry-versus-post-entry distinction is *not* observable to the generic
external manager stub; only an explicit adapter-proven `ErrInstallNotStarted`
permits a post-call fallback. Do not interpret `failure-before` without that
proof as grounds for retry. See the [015 report](../2026-11-22-fallback-safety-repair-015.md).
