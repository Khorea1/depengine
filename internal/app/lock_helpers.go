package app

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/lock"
)

// loadLockfile reads, frozen-validates, and applies legacy v1 pins. V2 locks
// are decoded by universal-lock consumers and never mutate the schema through
// their compatibility ToolPin payload.
func loadLockfile(schemaPath string, s *config.Schema, frozen bool, lg *slog.Logger, override ...string) (*lock.Lock, error) {
	lockPath := lock.Path(schemaPath, override...)
	lk, err := lock.Load(lockPath)
	if err != nil {
		if frozen {
			lg.Error("--frozen-lockfile requires a readable lockfile", "path", lockPath, "error", err)
			return nil, exitWithCode(2)
		}
		lg.Warn("lockfile corrupted, continuing without lock", "path", lockPath, "error", err)
		lk = nil
	}
	if frozen && lk == nil {
		lg.Error("--frozen-lockfile requires lockfile — run 'depengine update' first", "path", lockPath)
		return nil, exitWithCode(2)
	}
	if lk != nil {
		if err := lock.ValidateCatalogLockVersion(s, lk); err != nil {
			lg.Error("lockfile cannot pin catalog recipes", "error", err)
			return nil, exitWithCode(2)
		}
	}
	if frozen {
		if err := lock.ValidateFrozen(s, lk); err != nil {
			lg.Error("--frozen-lockfile requires an up-to-date supported lock", "error", err)
			return nil, exitWithCode(2)
		}
	}
	if lk != nil {
		if lk.Version == lock.CurrentVersion {
			if _, err := lk.ProjectionDocument(); err != nil {
				return nil, fmt.Errorf("load universal lock projection: %w", err)
			}
		} else {
			lock.ApplyLegacyV1(s, lk)
		}
	}
	return lk, nil
}

// saveResolvedLegacyInstallLock persists the identity resolved before execution.
func saveResolvedLegacyInstallLock(lockPath string, resolved *lock.Lock, lg *slog.Logger, diagnose bool) {
	if resolved == nil {
		return
	}
	if err := lock.Save(lockPath, resolved); err != nil {
		lg.Warn("save lock", "error", err)
		return
	}
	if diagnose {
		lg.Debug("lock saved", "path", lockPath, "pinned", len(resolved.Tools))
	}
}

// validateInstallPackageLockIdentity rejects stale mutable package identity before any remote
// resolution. This closes the failure path where resolving the new selector
// itself fails and install might otherwise continue without a concrete pin.
func validateInstallPackageLockIdentity(s *config.Schema, l *lock.Lock) error {
	if s == nil || l == nil {
		return nil
	}
	if l.Version == lock.CurrentVersion {
		return nil
	}
	for name, tool := range s.Tools {
		if tool == nil {
			continue
		}
		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			if method == nil {
				continue
			}
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			if method.Kind != "npm" && method.Kind != "pnpm" && method.Kind != "yarn" {
				continue
			}
			key := fmt.Sprintf("%s/%s/%d", name, method.Kind, idx)
			pin, ok := l.Tools[key]
			if !ok || pin.PackageSelector == "" {
				continue
			}
			if !lock.MatchesPackagePin(name, method, pin) {
				return fmt.Errorf("lock: package, registry, or version request changed for %q; run 'depengine update' to accept the change", key)
			}
		}
	}
	return nil
}

// mergeInstallLock preserves the existing lock's identity hashes while adding
// newly resolved pin fields. Only an explicit update may accept identity drift.
// A changed package identity is rejected before merge so install cannot
// silently execute an unpinned request while retaining the stale lock identity.
// A v2 universal projection is preserved verbatim: install consumes it but
// never regenerates it — update is the operation that accepts/recalculates
// identity. Partial/profile installs therefore keep projection entries for
// tools outside the current resolution scope.
func mergeInstallLock(oldLock, newLock *lock.Lock) (*lock.Lock, error) {
	if oldLock != nil && newLock != nil {
		for key, oldPin := range oldLock.Tools {
			if oldPin.PackageSelector == "" {
				continue
			}
			freshPin, ok := newLock.Tools[key]
			if !ok || freshPin.PackageSelector == "" || freshPin.PackageSelector == oldPin.PackageSelector {
				continue
			}
			return nil, fmt.Errorf("lock: package or registry changed for %q; run 'depengine update' to accept the change", key)
		}
	}
	newLock = lock.Merge(oldLock, newLock)
	if oldLock == nil {
		return newLock, nil
	}
	// Preserve the v2 universal projection verbatim. lock.Merge already does
	// this when fresh carries no projection — the only shape ResolveLegacyV1
	// produces today, so install always keeps the existing projection here.
	// A projection carried by fresh would win instead (as in lock.Merge);
	// install never regenerates one either way.
	if oldLock.Version == lock.CurrentVersion && oldLock.UniversalProjection != "" {
		if newLock.UniversalProjection == "" {
			newLock.UniversalProjection = oldLock.UniversalProjection
		}
		newLock.Version = lock.CurrentVersion
	}
	for name, oldHash := range oldLock.MethodsHash {
		newHash, exists := newLock.MethodsHash[name]
		if !exists || newHash != oldHash {
			newLock.MethodsHash[name] = oldHash
		}
	}
	if newLock.SourceHash == nil {
		newLock.SourceHash = make(map[string]string, len(oldLock.SourceHash))
	}
	for key, oldHash := range oldLock.SourceHash {
		newHash, exists := newLock.SourceHash[key]
		if !exists || newHash != oldHash {
			newLock.SourceHash[key] = oldHash
		}
	}
	for key := range newLock.SourceHash {
		if _, existed := oldLock.SourceHash[key]; existed {
			continue
		}
		if _, toolWasLocked := oldLock.MethodsHash[lockCandidateToolName(key)]; toolWasLocked {
			delete(newLock.SourceHash, key)
		}
	}
	return newLock, nil
}

func lockCandidateToolName(key string) string {
	last := strings.LastIndexByte(key, '/')
	if last <= 0 {
		return ""
	}
	previous := strings.LastIndexByte(key[:last], '/')
	if previous <= 0 {
		return ""
	}
	return key[:previous]
}

// hasLockableMutableSelectors reports whether first install must create a lock
// for a mutable selector that legacy lock v1 can make immutable: direct Git or
// Cargo Git branch/tag selectors, container tags, and plain unversioned npm, pnpm, or Yarn Classic packages.
func hasLockableMutableSelectors(s *config.Schema) bool {
	for _, tool := range s.Tools {
		for _, method := range tool.Methods {
			if method == nil {
				continue
			}
			if method.Kind == "npm" || method.Kind == "pnpm" || method.Kind == "yarn" {
				if version, _ := method.Config["version"].(string); version == "" {
					pkg, _ := method.Config["pkg"].(string)
					if pkg == "" {
						pkg = tool.Name
					}
					if ecosystem.IsNPMRegistryPackage(pkg) {
						return true
					}
				}
				continue
			}
			if method.Kind == "container" {
				if digest, _ := method.Config["digest"].(string); digest == "" {
					return true
				}
				continue
			}
			if method.Kind != "git" && method.Kind != "cargo" {
				continue
			}
			if method.Kind == "cargo" {
				if source, _ := method.Config["git"].(string); source == "" {
					continue
				}
			}
			branch, _ := method.Config["branch"].(string)
			tag, _ := method.Config["tag"].(string)
			if branch != "" || tag != "" {
				return true
			}
		}
	}
	return false
}

// hasLatestPlaceholders checks whether any validated method needs a latest
// release resolved. Repository-backed methods are identified by their resolved
// config shape rather than by method kind. Used by install to decide whether
// auto-resolution is needed when no lockfile exists.
func hasLatestPlaceholders(s *config.Schema) bool {
	for _, tool := range s.Tools {
		for _, method := range tool.Methods {
			if _, hasRepo := method.Config["repo"]; hasRepo {
				branch, _ := method.Config["branch"].(string)
				release, _ := method.Config["release"].(string)
				if branch == "" && (release == "" || release == "latest") {
					return true
				}
			}
			if url, ok := method.Config["url"].(string); ok && strings.Contains(url, "{latest}") {
				return true
			}
		}
	}
	return false
}
