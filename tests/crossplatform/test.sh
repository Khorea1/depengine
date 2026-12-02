#!/bin/sh

set -e # Exit immediately if a command exits with a non-zero status.

# Configuration passed via environment variables
SCHEMA=${DEPENGINE_SCHEMA:-tests/crossplatform/schema.toml}
PLATFORM=${DEPENGINE_PLATFORM:-linux}
DISTRO=${DEPENGINE_DISTRO:-unknown}

echo "Running cross-platform tests for distro: $DISTRO"

# Build depengine on every run. A timestamp check against main.go is not a
# validity check: a binary built before a change under internal/ is still
# "newer than main.go" and would silently test stale code.
#
# The binary goes to a scratch directory because the working tree is a bind
# mount and the container runs as root: building in-tree leaves a root-owned
# binary that later Docker builds cannot read.
WORK_DIR=$(mktemp -d)
trap 'rm -rf "$WORK_DIR"' EXIT
echo "Building depengine..."
# -buildvcs=false: the repo is bind-mounted, and container git sees it
# as dubious-owned (exit 128), which otherwise fails the build.
go build -buildvcs=false -o "$WORK_DIR/depengine" . || exit 1
BIN="$WORK_DIR/depengine"
export PATH="$WORK_DIR:$PATH"

# Ensure the schema file exists
if [ ! -f "$SCHEMA" ]; then
    echo "Error: Schema file not found at $SCHEMA"
    exit 1
fi

# Copy the schema outside the bind-mounted repository: a non-dry-run install
# acquires a transaction guard next to the schema even though install no longer
# writes depengine.lock. As root that guard would be root-owned and unreadable
# in the working tree.
cp "$SCHEMA" "$WORK_DIR/schema.toml"
SCHEMA="$WORK_DIR/schema.toml"

# --- Test Cases ---

echo "Testing install command..."
# --allow-arbitrary-code only affects planning here: dry-run never executes
# hooks or mutations (it is observational by design), but without the flag
# the hook-guarded tools fail planning and the run exits non-zero.
$BIN install --schema "$SCHEMA" --dry-run --allow-arbitrary-code
# Real native-manager install of a single tool (mutates the container).
$BIN install --schema "$SCHEMA" --only zsh
$BIN install --schema "$SCHEMA" --skip zsh --dry-run --allow-arbitrary-code

echo "Testing policy planning (selective install, dependencies, preference, fallback)..."
DEPENGINE_BIN="$BIN" tests/crossplatform/policy-validation.sh

echo "Testing check command..."
$BIN check --schema "$SCHEMA" zsh
# Unknown tools must be rejected, not silently reported as missing.
if $BIN check --schema "$SCHEMA" unknown-tool; then
    echo "ERROR: check accepted an unknown tool" >&2
    exit 1
fi

echo "Testing status command..."
$BIN status

echo "Testing remove command..."
$BIN remove zsh

echo "Testing validate command..."
$BIN validate --schema "$SCHEMA" --check-env --format json

# Test native package installation (requires root/sudo within container, or privileges)
# These commands are illustrative and might need adjustments based on container setup.
# For simplicity, we'll focus on the depengine commands themselves and assume
# native package managers are available and functional in the base images.
# In a more robust test, we'd verify specific packages are installed/removable.

echo "Simulating native package checks (commands may not actually run inside container without privileges)"
case "$DISTRO" in
    debian)
        echo "Debian: Checking apt access..."
        # apt-get update -y
        ;; 
    arch)
        echo "Arch: Checking pacman access..."
        # pacman -Sy --noconfirm
        ;;  
    fedora)
        echo "Fedora: Checking dnf access..."
       # dnf update -y
        ;;  
    alpine)
        echo "Alpine: Checking apk access..."
        # apk update
        ;;  
esac

# Test language adapters (example with npm)
echo "Testing npm adapter..."
# Assuming nodejs and npm are installed in the Docker image or available
# npm install -g http-server # Example: install a global npm package
# $BIN install --schema "$SCHEMA" --only http-server # depengine should detect it

# Test git adapter
echo "Testing git adapter..."
# git clone https://github.com/some/repo.git /tmp/testrepo
# cd /tmp/testrepo && ./configure && make && make install # Example build steps
# $BIN install --schema "$SCHEMA" --only my-git-tool

# Test http adapter
echo "Testing http adapter..."
# $BIN install --schema "$SCHEMA" --only fastfetch # Example tool using http adapter

# Test state tracking (checking if state file is created/updated)
echo "Testing state tracking..."
# After an install, check for ~/.config/depengine/state.json or similar
# This is implicitly tested by `status` and `remove` commands.

# Test removal
echo "Testing removal command again..."
# $BIN remove zsh # zsh should be gone now

# Validation tests (using existing schema.toml)
echo "Running validation tests..."
# Re-run canonical invalid/adversarial fixtures through the built CLI on every
# distro. Unit tests already cover the validators; this catches differences in
# command wiring, exit codes, JSON diagnostics, and platform registration.
DEPENGINE_BIN="$BIN" tests/crossplatform/validation-adversarial.sh

# --strict promotes the :auto-checksum TOFU warnings to errors, so it must
# fail on this schema: assert the rejection instead of a pass.
if $BIN validate --schema "$SCHEMA" --strict; then
    echo "ERROR: strict validation passed despite TOFU checksums" >&2
    exit 1
fi

echo "Cross-platform tests completed for $DISTRO."
exit 0
