package app

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/platform"
)

// loadLockfile reads, frozen-validates, and applies legacy v1 pins. V2 locks
// are decoded by universal-lock consumers and never mutate the schema through
// their compatibility ToolPin payload.
func loadLockfile(schemaPath string, s *config.Schema, frozen bool, facts *platform.Facts, lg *slog.Logger, override ...string) (*lock.Lock, error) {
	lockPath := lock.Path(schemaPath, override...)
	lk, err := lock.Load(lockPath)
	if err != nil {
		lg.Error("install requires a readable lockfile when one exists", "path", lockPath, "error", err)
		return nil, exitWithCode(2)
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
	if lk != nil && lk.Version == lock.CurrentVersion && !frozen {
		if err := lk.ValidateAndroid(s, facts); err != nil {
			return nil, err
		}
		if err := lock.ValidateRecipeDigests(s, lk); err != nil {
			lg.Error("lockfile cannot pin catalog recipes", "error", err)
			return nil, exitWithCode(2)
		}
	}
	if frozen {
		if err := lock.ValidateFrozenForHost(s, lk, facts, lockCoverageSelector(s, facts, lg)); err != nil {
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

// lockCoverageSelector adapts the executor's host-aware method selection to
// lock coverage checks. It returns nil when no host facts are available, which
// keeps whole-schema validation strict.
func lockCoverageSelector(s *config.Schema, facts *platform.Facts, loggers ...*slog.Logger) lock.ToolCoverageSelector {
	if s == nil || facts == nil {
		return nil
	}
	e := exec.New()
	exec.WithFacts(facts)(e)
	exec.WithDefaultMethodOrder(s.Defaults.MethodOrder)(e)
	if len(loggers) != 0 {
		return frozenTargetReport{e, loggers[0]}
	}
	return e
}

type frozenTargetReport struct {
	ex  *exec.Executor
	log *slog.Logger
}

func (r frozenTargetReport) LockToolApplies(tool *config.Tool, clan string) (bool, error) {
	decision := r.ex.TargetDecision(tool, clan)
	reportTargetReasons(r.log, tool.Name, decision)
	return decision.Applies, decision.Err
}

func reportTargetReasons(log *slog.Logger, name string, decision exec.TargetDecision) {
	for _, reason := range decision.Reasons {
		log.Info("target applicability", "tool", name, "reason_code", reason)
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
