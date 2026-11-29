package exec

import (
	"sync"

	"github.com/Khorea1/depengine/internal/native"
)

// managerLockedKinds are method kinds whose mutation contends on a single
// package-manager database or lock file. Two installs for the same manager must
// not overlap even when the dependency graph puts them on the same level and
// --jobs permits concurrency: the second invocation fails on the lock or, for
// managers without a lock, corrupts their state.
var managerLockedKinds = map[string]bool{
	"native":   true,
	"aur":      true,
	"deb":      true,
	"flatpak":  true,
	"snap":     true,
	"cask":     true,
	"mas":      true,
	"choco":    true,
	"scoop":    true,
	"winget":   true,
	"conda":    true,
	"nix":      true,
	"sdkman":   true,
	"asdf":     true,
	"steamcmd": true,
}

// managerDatabaseKey names the physical package database a native manager
// mutates. Managers that share one database must share one serialization slot:
// apt, dpkg and Termux's pkg all drive dpkg, and yum/dnf share rpm.
func managerDatabaseKey(clan, managerName string) string {
	switch {
	case native.IsDpkgClan(clan):
		return "dpkg"
	case native.IsRpmClan(clan):
		return "rpm"
	case managerName == "pacman":
		return "pacman"
	}
	return managerName
}

// exclusiveManagerKey returns the serialization key for a method kind. Native
// installs key on the resolved package database so hosts that know several
// managers still serialize per actual database; AUR helpers and the dedicated
// deb method write those same databases, so they share the slot instead of
// racing a native install for the same lock.
func exclusiveManagerKey(kind, clan, nativeManagerName string) (string, bool) {
	if !managerLockedKinds[kind] {
		return "", false
	}
	switch kind {
	case "native":
		if nativeManagerName != "" {
			return "db:" + managerDatabaseKey(clan, nativeManagerName), true
		}
		return "native", true
	case "aur":
		return "db:pacman", true
	case "deb":
		return "db:dpkg", true
	}
	return kind, true
}

// lockExclusiveManager blocks until the manager's install slot is free and
// returns the unlock function. Package managers with no shared lock (downloads,
// builds, language package managers that support concurrent installs) get a
// no-op unlock so they keep running in parallel.
func (ex *Executor) lockExclusiveManager(kind, clan, nativeManagerName string) func() {
	key, ok := exclusiveManagerKey(kind, clan, nativeManagerName)
	if !ok {
		return func() {}
	}
	actual, _ := ex.managerLocks.LoadOrStore(key, &sync.Mutex{})
	mu := actual.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
