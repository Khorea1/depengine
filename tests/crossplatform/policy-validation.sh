#!/bin/sh
# Policy validation: selective installation, transitive dependencies, method
# preference and fallback.
#
# Runs the built CLI against tests/crossplatform/policy.toml and asserts the
# planning decisions. Every command is a dry-run or a read-only `why`, so no
# package manager is invoked and nothing on the host is mutated.
#
# Environment:
#   DEPENGINE_BIN      binary to exercise (default: ./depengine)
#   DEPENGINE_POLICY_SCHEMA  schema path (default: tests/crossplatform/policy.toml)
#   DEPENGINE_POLICY_WORK    scratch dir (default: a new mktemp directory).
#                            Only a directory created here is removed on exit;
#                            a caller-provided directory is left untouched.
#
# The fixture relies on `snap` being absent so the preferred candidate is
# unavailable. That is asserted, so a host that happens to ship snap fails
# loudly instead of producing a false pass.

set -eu

BIN=${DEPENGINE_BIN:-./depengine}
SCHEMA=${DEPENGINE_POLICY_SCHEMA:-tests/crossplatform/policy.toml}
if [ -n "${DEPENGINE_POLICY_WORK:-}" ]; then
	WORK=$DEPENGINE_POLICY_WORK
	OWN_WORK=0
else
	WORK=$(mktemp -d)
	OWN_WORK=1
fi
cleanup() {
	if [ "$OWN_WORK" = 1 ]; then
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT

export XDG_CONFIG_HOME="$WORK/config"
mkdir -p "$XDG_CONFIG_HOME"

fail() {
	echo "policy validation: $*" >&2
	if [ -s "$WORK/stderr.log" ]; then
		echo "--- last command stderr ---" >&2
		tail -n 20 "$WORK/stderr.log" >&2
	fi
	exit 1
}

[ -x "$BIN" ] || fail "binary is not executable: $BIN"
[ -f "$SCHEMA" ] || fail "schema not found: $SCHEMA"

# Run against a copy in scratch space. These commands are read-only: a dry-run
# install and `why` neither write depengine.lock nor acquire a transaction
# guard. The copy keeps the fixture independent of an operator-local lockfile
# that may already sit next to the repository path.
cp "$SCHEMA" "$WORK/schema.toml"
SCHEMA="$WORK/schema.toml"

run_json() { # run_json <out> <command> [args...]
	out=$1
	shift
	"$BIN" "$@" --schema "$SCHEMA" --no-manifest --json >"$out" \
		2>>"$WORK/stderr.log" ||
		fail "command failed: $*"
}

# Tool names from an install report, sorted and comma-joined.
install_tools() {
	awk -F'"' '/^        "tool": "/ {print $4}' "$1" | sort | tr '\n' ',' | sed 's/,$//'
}

# Candidate kinds in evaluation order: "kind,kind,...".
why_candidate_kinds() {
	awk -F'"' '
		/"candidates": \[/ {in_c = 1; next}
		in_c && /"selected": \{/ {in_c = 0}
		in_c && /^        "kind": "/ {
			printf "%s%s", sep, $4
			sep = ","
		}
	' "$1"
}

# Candidate kinds with their status, in evaluation order: "kind=status,...".
why_candidates() {
	awk -F'"' '
		/"candidates": \[/ {in_c = 1; next}
		in_c && /"selected": \{/ {in_c = 0}
		in_c && /^        "kind": "/ {pending = $4}
		in_c && pending != "" && /^        "status": "/ {
			printf "%s%s=%s", sep, pending, $4
			sep = ","
			pending = ""
		}
	' "$1"
}

why_selected() {
	awk -F'"' '/"selected": \{/ {s = 1; next} s && /^      "kind": "/ {print $4; exit}' "$1"
}

expect_eq() { # expect_eq <label> <expected> <actual>
	[ "$2" = "$3" ] || fail "$1: expected '$2', got '$3'"
}

expect_contains() { # expect_contains <label> <needle> <haystack>
	case "$3" in
	*"$2"*) ;;
	*) fail "$1: '$2' not found in '$3'" ;;
	esac
}

# 1. A full plan covers every declared tool.
run_json "$WORK/all.json" install --dry-run
expect_eq "full plan tools" "base,dependent,filtered,http-preferred,preferred" \
	"$(install_tools "$WORK/all.json")"

# 2. --only narrows the plan to the selected root.
run_json "$WORK/only.json" install --dry-run --only dependent
expect_eq "--only dependent tools" "base,dependent" "$(install_tools "$WORK/only.json")"

# 3. A required dependency cannot be skipped away: `dependent` requires `base`,
#    so --skip base still plans it.
run_json "$WORK/skip.json" install --dry-run --only dependent --skip base
expect_eq "required dependency survives --skip" "base,dependent" \
	"$(install_tools "$WORK/skip.json")"

# 4. Preference with fallback: the preferred snap candidate is unavailable,
#    and the native fallback is selected instead.
run_json "$WORK/preferred.json" why preferred
expect_eq "fallback selected" "native" "$(why_selected "$WORK/preferred.json")"
expect_contains "preferred candidate stays in the audit" "snap=skip_unavailable" \
	"$(why_candidates "$WORK/preferred.json")"
expect_contains "native fallback is evaluated" "native=" \
	"$(why_candidates "$WORK/preferred.json")"

# 5. method_prefer reorders candidates: http precedes native and is selected.
#    Statuses are environment-dependent (already installed vs would install),
#    so only the order and the selection are asserted here.
run_json "$WORK/http.json" why http-preferred
expect_eq "preferred method selected" "http" "$(why_selected "$WORK/http.json")"
expect_eq "preference reorders candidates" "http,native" \
	"$(why_candidate_kinds "$WORK/http.json")"

# 6. method_only filters without reordering: the excluded candidate is kept in
#    the audit as skip_policy and can never be selected.
run_json "$WORK/filtered.json" why filtered
expect_eq "method_only selected" "native" "$(why_selected "$WORK/filtered.json")"
expect_contains "excluded candidate is filtered, not removed" "snap=skip_policy" \
	"$(why_candidates "$WORK/filtered.json")"

echo "policy validation passed: selective install, transitive dependencies, preference, fallback"
