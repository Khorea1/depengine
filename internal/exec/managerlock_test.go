package exec

import (
	"context"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/state"
)

func TestExclusiveManagerKeyCollapsesSharedPackageDatabases(t *testing.T) {
	for _, tc := range []struct {
		name       string
		kind       string
		clan       string
		manager    string
		wantKey    string
		wantLocked bool
	}{
		{name: "native pacman", kind: "native", clan: "arch", manager: "pacman", wantKey: "db:pacman", wantLocked: true},
		{name: "aur drives pacman", kind: "aur", clan: "arch", manager: "pacman", wantKey: "db:pacman", wantLocked: true},
		{name: "paru alias drives pacman", kind: "paru", clan: "arch", manager: "pacman", wantKey: "db:pacman", wantLocked: true},
		{name: "yay alias drives pacman", kind: "yay", clan: "arch", manager: "pacman", wantKey: "db:pacman", wantLocked: true},
		{name: "native apt drives dpkg", kind: "native", clan: "debian", manager: "apt", wantKey: "db:dpkg", wantLocked: true},
		{name: "deb drives dpkg", kind: "deb", clan: "debian", manager: "apt", wantKey: "db:dpkg", wantLocked: true},
		{name: "pacstall drives dpkg", kind: "pacstall", clan: "debian", manager: "apt", wantKey: "db:dpkg", wantLocked: true},
		{name: "explicit apt drives dpkg", kind: "apt", clan: "debian", manager: "apt", wantKey: "db:dpkg", wantLocked: true},
		{name: "explicit pacman drives pacman", kind: "pacman", clan: "arch", manager: "pacman", wantKey: "db:pacman", wantLocked: true},
		{name: "explicit dnf drives rpm", kind: "dnf", clan: "fedora", manager: "dnf", wantKey: "db:rpm", wantLocked: true},
		{name: "explicit winget drives winget", kind: "winget", clan: "windows", manager: "winget", wantKey: "db:winget", wantLocked: true},
		{name: "termux pkg drives dpkg", kind: "native", clan: "termux", manager: "pkg", wantKey: "db:dpkg", wantLocked: true},
		{name: "native dnf drives rpm", kind: "native", clan: "fedora", manager: "dnf", wantKey: "db:rpm", wantLocked: true},
		{name: "unknown native manager", kind: "native", clan: "unknown", manager: "", wantKey: "native", wantLocked: true},
		{name: "flatpak keeps its own slot", kind: "flatpak", clan: "debian", manager: "apt", wantKey: "flatpak", wantLocked: true},
		{name: "unlocked language manager", kind: "npm", clan: "debian", manager: "apt", wantKey: "", wantLocked: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, locked := exclusiveManagerKey(tc.kind, tc.clan, tc.manager)
			if key != tc.wantKey || locked != tc.wantLocked {
				t.Fatalf("exclusiveManagerKey(%q, %q, %q) = (%q, %t), want (%q, %t)", tc.kind, tc.clan, tc.manager, key, locked, tc.wantKey, tc.wantLocked)
			}
		})
	}
}

// AUR must wait for a concurrent native pacman install in the same process:
// both invoke pacman against one database, and sharing the slot is what the
// exclusiveManagerKey comment promises.
func TestAurAndNativePacmanShareTheManagerSlot(t *testing.T) {
	nativeKey, ok := exclusiveManagerKey("native", "arch", "pacman")
	if !ok {
		t.Fatal("native pacman is not manager-locked")
	}
	aurKey, ok := exclusiveManagerKey("aur", "arch", "pacman")
	if !ok {
		t.Fatal("aur is not manager-locked")
	}
	if nativeKey != aurKey {
		t.Fatalf("native pacman key %q and aur key %q must match", nativeKey, aurKey)
	}
	debKey, ok := exclusiveManagerKey("deb", "arch", "pacman")
	if !ok {
		t.Fatal("deb is not manager-locked")
	}
	if debKey == nativeKey {
		t.Fatalf("deb (dpkg) must not share the pacman slot %q", nativeKey)
	}
}

// Force the inverse acquisition order without sleeps: the first worker owns
// the manager and the prepared worker owns state. The first must be able to
// publish its marker before releasing the manager.
func TestPreparedWaiterYieldsStateToManagerOwner(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ex := New()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	release, err := ex.lockExclusiveManager(ctx, "native", "arch", "pacman", nil)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := state.LoadLockedContext(ctx)
	if err != nil {
		release()
		t.Fatal(err)
	}
	tx := &sourcePreparationTransaction{locked: locked}
	done := make(chan error, 1)
	go func() {
		unlock, err := ex.lockExclusiveManager(ctx, "aur", "arch", "pacman", tx)
		if err == nil {
			unlock()
		}
		done <- err
	}()
	owner, err := state.LoadLockedContext(ctx)
	if err == nil {
		err = persistInstallAttempts(owner, installEntry{tool: "other", method: "native", kind: "native"})
		_ = owner.Close()
	}
	release()
	waitErr := <-done
	defer func() { _ = tx.close() }()
	if err != nil || waitErr != nil {
		t.Fatalf("manager owner: %v, prepared waiter: %v", err, waitErr)
	}
	if tx.locked == nil || tx.locked.State().InstallAttempts["other"].Method != "native" {
		t.Fatal("prepared waiter did not reload the newly published evidence")
	}
}
