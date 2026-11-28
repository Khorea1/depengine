#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
    echo "usage: $0 <schema>" >&2
    exit 2
fi

SCHEMA=$1
BIN=${DEPENGINE_BIN:?DEPENGINE_BIN is required}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' 0
trap 'exit 1' 1 2 15
export XDG_CONFIG_HOME="$WORK/config"
export XDG_STATE_HOME="$WORK/state"
mkdir -p "$XDG_CONFIG_HOME" "$XDG_STATE_HOME"

echo "Checking host without a native package manager..."
if ! "$BIN" doctor --schema "$SCHEMA" --no-manifest >"$WORK/doctor" 2>&1; then
    cat "$WORK/doctor"
    echo "doctor failed on a host without a package manager" >&2
    exit 1
fi
if ! grep -q "default.*(none" "$WORK/doctor"; then
    cat "$WORK/doctor"
    echo "doctor did not report the absence of a default native manager" >&2
    exit 1
fi

if ! "$BIN" why demo --schema "$SCHEMA" --no-manifest >"$WORK/why" 2>&1; then
    cat "$WORK/why"
    echo "why failed on a host without a package manager" >&2
    exit 1
fi
if ! grep -q "unavailable" "$WORK/why"; then
    cat "$WORK/why"
    echo "why did not mark the native candidate unavailable" >&2
    exit 1
fi

if ! "$BIN" install --schema "$SCHEMA" --no-manifest --dry-run >"$WORK/install" 2>&1; then
    cat "$WORK/install"
    echo "dry-run failed instead of skipping the unavailable native method" >&2
    exit 1
fi
if ! grep -q "skipped" "$WORK/install"; then
    cat "$WORK/install"
    echo "dry-run did not skip the unavailable native method" >&2
    exit 1
fi
if grep -q "would install" "$WORK/install"; then
    cat "$WORK/install"
    echo "dry-run claimed a mutation without a package manager" >&2
    exit 1
fi

echo "No-manager smoke test passed."
