# 022 — Real npm external installation and ownership

Run a local npm package manager against a loopback registry and a disposable
npm global prefix. The package is first installed **directly with npm**, before
depengine is invoked. The probe then exercises observation, diagnostic output,
refused `remove --dry-run`/`remove`, `forget` without uninstall, repeated
observation, explicit external cleanup, a new managed installation and removal.
It confirms that `apt-get`, `sudo`, `pacman`, `dnf` and other common native
command names were never invoked through `PATH` (not absolute path calls).

The reference environment is Debian 13 with npm 10.9.2, Go 1.27.4 and
Python 3.13. The fixture performs no network requests beyond loopback and
uses `HOME`, XDG directories and npm prefix/cache isolated under `--out`.

From the repository root (with Go and dependencies configured):

```sh
go build -o /tmp/depengine-external-022 .
python3 -B docs/research/observed-ownership-022/probe.py \
  --binary /tmp/depengine-external-022 \
  --out /tmp/depengine-external-022-unique-run
```

The `--out` directory must not exist. It retains an `observed.json` normalized
result. Do not run against valuable global package-manager inventories. Only
fixtures' disposable prefixes are intended to be mutated. `forget` does not
remove anything physical. This probe does not determine whether an existing
legacy state record was originally depengine-managed.
