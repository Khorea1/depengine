#!/bin/sh
# Real dnf-copr source-preparation crash recovery on Fedora's dnf5.
#
# Runs one disposable Fedora container against a real Copr project. The
# `dnf` on PATH is a pass-through wrapper that performs the real
# `dnf copr enable` and then pauses, so depengine can be killed after the
# host mutation but before the preparation journal is committed. Requires
# network access and Docker or Podman.
#
#   go build -o /tmp/depengine .   # or let the script build a static binary
#   tests/platform/preparation-recovery.sh
#
# IMAGE, COPR and PACKAGE may be overridden.
set -eu

IMAGE=${IMAGE:-fedora:latest}
COPR=${COPR:-seaweed/starship}
PACKAGE=${PACKAGE:-starship}

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/depengine-preparation-XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM

binary=${DEPENGINE_BIN:-}
if [ -z "$binary" ]; then
	binary=$work/depengine
	(cd "$repo_root" && CGO_ENABLED=0 go build -o "$binary" .)
fi

cat >"$work/schema.toml" <<EOF
schema_version = 1
[tools.$PACKAGE]
[tools.$PACKAGE.copr]
kind = "native"
pkg = "$PACKAGE"
sources = [{ kind = "dnf-copr", name = "$COPR" }]
EOF

cat >"$work/probe.sh" <<'PROBE'
set -eu

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

contains() {
	grep -F -q -- "$2" "$1" || fail "$3"
}

if ! command -v dnf5 >/dev/null 2>&1; then
	fail "image has no dnf5 binary at /usr/bin/dnf5"
fi

mkdir -p /tmp/wrap
cat >/tmp/wrap/dnf <<'WRAP'
#!/bin/sh
if [ "$1" = "copr" ] && [ "$2" = "enable" ]; then
	/usr/bin/dnf5 "$@" || exit $?
	printf 'enabled\n' >>/tmp/effects
	if [ -e /tmp/pause ]; then
		echo $$ >/tmp/paused.tmp
		mv /tmp/paused.tmp /tmp/paused
		while [ ! -e /tmp/release ]; do sleep 0.05; done
	fi
	exit 0
fi
if [ "$1" = "copr" ] && [ "$2" = "remove" ]; then
	printf 'removed\n' >>/tmp/effects
fi
exec /usr/bin/dnf5 "$@"
WRAP
chmod +x /tmp/wrap/dnf

cp /probe/schema.toml /tmp/schema.toml
export PATH="/tmp/wrap:$PATH"
state=/root/.local/state/depengine/state.json
touch /tmp/pause

/depengine install --schema /tmp/schema.toml --no-manifest --no-catalog >/tmp/install.log 2>&1 &
pid=$!
i=0
while [ ! -e /tmp/paused ]; do
	i=$((i + 1))
	[ "$i" -lt 600 ] || {
		cat /tmp/install.log >&2
		fail "dnf copr enable did not reach the pause barrier"
	}
	sleep 0.1
done
hook=$(cat /tmp/paused)
kill -0 "$pid" 2>/dev/null || fail "depengine exited before the crash boundary"

kill -9 "$pid"
wait "$pid" 2>/dev/null || true
kill -0 "$hook" 2>/dev/null || fail "real dnf copr enable did not survive depengine death"
echo "PASS: real dnf copr enable is still active after depengine was killed"

[ "$(cat /tmp/effects)" = "enabled" ] || fail "real dnf copr enable did not run exactly once"
echo "PASS: the real copr repository was enabled before the crash"

contains "$state" '"status": "applying"' "preparation journal does not record the applying phase"
contains "$state" '"applying": "source-0"' "preparation journal does not name the source mutation"
contains "$state" '"tools": {}' "crash boundary claimed an installed tool"
command -v starship >/dev/null 2>&1 && fail "the package was installed before preparation recovery"
echo "PASS: durable preparation journal records the applying source and no installed tool"

/depengine why "$PACKAGE" --json --schema /tmp/schema.toml --no-manifest --no-catalog >/tmp/why.json
contains /tmp/why.json '"reason_code": "preparation_recovery_pending"' "why did not report the preparation boundary"
echo "PASS: why reports the preparation recovery boundary"

/depengine audit --json --schema /tmp/schema.toml --no-manifest --no-catalog >/tmp/audit.json || true
contains /tmp/audit.json 'E_PREPARATION_RECOVERY_PENDING' "audit did not report the preparation boundary"
echo "PASS: audit reports the preparation boundary as an error"

set +e
/depengine remove "$PACKAGE" --schema /tmp/schema.toml >/tmp/remove.log 2>&1
code=$?
set -e
[ "$code" = 3 ] || fail "remove under a preparation journal exited $code, want 3"
echo "PASS: remove refuses to mutate while preparation is unresolved"

touch /tmp/release
i=0
while kill -0 "$hook" 2>/dev/null; do
	i=$((i + 1))
	[ "$i" -lt 600 ] || fail "real dnf copr enable did not exit"
	sleep 0.1
done

/depengine install --schema /tmp/schema.toml --no-manifest --no-catalog >/tmp/recover.log 2>&1 ||
	{
		cat /tmp/recover.log >&2
		fail "install did not recover the preparation journal"
	}
command -v "$PACKAGE" >/dev/null 2>&1 || fail "recovery did not install the package"
expected='enabled
removed
enabled'
[ "$(cat /tmp/effects)" = "$expected" ] || {
	echo "--- effects ---" >&2
	cat /tmp/effects >&2
	fail "unexpected recovery mutation sequence"
}
echo "PASS: recovery rolled back the unclaimed source and the new install prepared it again"
grep -F -q '"preparation_journals"' "$state" && fail "recovery left the preparation journal"
grep -F -q '"kind": "source"' "$state" || fail "recovery did not claim the prepared source"
echo "PASS: the new install claimed the prepared source and installed the package"

/depengine install --schema /tmp/schema.toml --no-manifest --no-catalog >/tmp/repeat.log 2>&1
grep -F -q 'already installed' /tmp/repeat.log || fail "repeat install was not idempotent"
[ "$(cat /tmp/effects)" = "$expected" ] || fail "repeat install mutated the prepared source"
echo "PASS: repeat install is idempotent"

/depengine remove "$PACKAGE" --schema /tmp/schema.toml >/tmp/remove2.log 2>&1
command -v "$PACKAGE" >/dev/null 2>&1 && fail "removal left the package installed"
[ -z "$(dnf5 copr list)" ] || fail "removal left the depengine-owned copr source"
echo "PASS: removal releases the package and the depengine-owned copr source"
PROBE

docker run --rm \
	-e DEPENGINE_NOSUDO=1 \
	-e COPR="$COPR" \
	-e PACKAGE="$PACKAGE" \
	-v "$binary:/depengine:ro" \
	-v "$work/schema.toml:/probe/schema.toml:ro" \
	-v "$work/probe.sh:/probe.sh:ro" \
	--entrypoint /bin/sh \
	"$IMAGE" /probe.sh
