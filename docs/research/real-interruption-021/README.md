# 021 — Real npm process interruption and bounded recovery

The probe runs the actual depengine CLI, npm and a locally packed npm test
package. The local package's `postinstall` writes one external marker and
waits indefinitely. Only after that file exists, the harness enumerates
process descendants and sends `SIGKILL` to **all descendant process groups**
(including npm's independent group) before killing depengine's group. It
then confirms that no test npm installer process remains. Killing only the
depengine process group is insufficient on this host.

The test then reads npm's real global-prefix inventory and depengine's
persisted state, invokes depengine a second time, and checks that unresolved
installer effects block automatic adoption. It explicitly uninstalls the
possibly incomplete package with npm, uses `depengine forget probe` to
acknowledge inspection, reinstalls normally, and removes via depengine.

Requirements: Linux/POSIX process groups (`os.killpg`), `ps`, Node/npm, Python 3, a
locally built Go depengine binary and permission to use a loopback port.
No internet access is needed. Every HOME/XDG/state/cache/npm prefix is
under the chosen empty disposable output directory. Guard commands shadow
common native system managers; the fixture must never run host-native
mutations. Do not reuse a nonempty directory.

```sh
python3 docs/research/real-interruption-021/probe.py \
  /absolute/path/to/depengine /tmp/depengine-021-first
```

The script exits nonzero on any failed assertion, stores stable
`observed.json` for comparison and a detailed, local `trace.json`. The
tracked reference `observed.json` was produced by a fresh run on Linux with
real npm 10.9.2. A separate `baseline-observed.json` records the behavior of
commit `6fccba86` before the fix, using the corrected process-tree
termination protocol. In that negative-control run, four recovery-contract
checks failed as expected while the harness cleanup checks passed.

**Limits:** only ordinary npm installs without source preparation/replacement,
not pipx interruptions, manager-internal recovery, arbitrary `pre_install`
hooks, native batch jobs, or platform-independent guarantees. An interrupted
installer may leave arbitrary external files; `forget` does not delete them.
