package exec

import (
	"context"
	"sync"

	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
)

// managerLockedKinds are method kinds whose mutation contends on a single
// package-manager database or lock file. Two installs for the same manager must
// not overlap even when the dependency graph puts them on the same level and
// --jobs permits concurrency: the second invocation fails on the lock or, for
// managers without a lock, corrupts their state.
var managerLockedKinds = map[string]bool{
	"native":  true,
	"aur":     true,
	"deb":     true,
	"flatpak": true,
	"snap":    true,
	"cask":    true,
	"mas":     true,
	"choco":   true,
	"scoop":   true,
	"winget":  true,
	"conda":   true,
	"nix":     true,
	"sdkman":  true,
	"asdf":    true,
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

// exclusiveManagerKey returns the serialization key for a method kind. Every
// kind that names a native package database keys on that database, so `native`,
// `aur`, `deb`, `pacstall`, and explicit manager kinds such as `apt`, `pacman`,
// or `winget` share one slot per physical database instead of racing.
func exclusiveManagerKey(kind, clan, nativeManagerName string) (string, bool) {
	// Alias kinds share their base kind's database: `paru` and `yay` are AUR
	// helpers, so they write pacman. Native manager names are left alone because
	// their database depends on the name, not on the host's `native` manager.
	if contract, ok := methodkind.Lookup(kind); ok && !native.IsNativeManagerName(kind) {
		kind = contract.Kind
	}
	if database := native.PackageDatabase(kind, clan); database != "" {
		return "db:" + database, true
	}
	if !managerLockedKinds[kind] {
		return "", false
	}
	if kind == "native" && nativeManagerName != "" {
		return "db:" + managerDatabaseKey(clan, nativeManagerName), true
	}
	return kind, true
}

// lockExclusiveManager blocks until the manager's install slot is free and
// returns the unlock function. Package managers with no shared lock (downloads,
// builds, language package managers that support concurrent installs) get a
// no-op unlock so they keep running in parallel.
func (ex *Executor) lockExclusiveManager(ctx context.Context, kind, clan, nativeManagerName string, tx *sourcePreparationTransaction) (func(), error) {
	key, ok := exclusiveManagerKey(kind, clan, nativeManagerName)
	if !ok {
		return func() {}, nil
	}
	actual, _ := ex.managerLocks.LoadOrStore(key, &sync.Mutex{})
	mu := actual.(*sync.Mutex)
	if mu.TryLock() {
		return mu.Unlock, nil
	}
	// An ordinary installer can hold the manager slot while saving its
	// entry marker. Never wait for that slot with the state lock held.
	if err := tx.suspend(); err != nil {
		return nil, err
	}
	mu.Lock()
	if err := tx.resume(ctx); err != nil {
		mu.Unlock()
		return nil, err
	}
	return mu.Unlock, nil
}
