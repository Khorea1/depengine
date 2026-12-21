package lock

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
)

// UsesAndroidGuard scopes the target evidence to declarations that use it.
// Include alternatives even if the current host selected a different one.
func UsesAndroidGuard(t *config.Tool) bool {
	guarded := func(c *config.Condition) bool { return c != nil && c.IsAndroid != nil }
	guardedHooks := func(hooks []config.Hook) bool {
		for _, h := range hooks {
			if guarded(h.When) {
				return true
			}
		}
		return false
	}
	for _, c := range t.RequiresWhen {
		if guarded(c) {
			return true
		}
	}
	if guardedHooks(t.PreInstall) || guardedHooks(t.PostInstall) {
		return true
	}
	for _, m := range t.Methods {
		if m == nil {
			continue
		}
		if guarded(m.When) || guardedHooks(m.PreInstall) || guardedHooks(m.PostInstall) {
			return true
		}
		for _, d := range m.Distributions {
			if guarded(d.When) {
				return true
			}
		}
	}
	return false
}

// SnapshotAndroid records evidence independently of the portable method hash.
// Absence of a key in older locks is different from an observed unknown.
func SnapshotAndroid(s *config.Schema, f *platform.Facts) map[string]string {
	value := "unknown"
	if f != nil && f.IsAndroid != nil {
		value = strconv.FormatBool(*f.IsAndroid)
	}
	var out map[string]string
	for name, t := range s.Tools {
		if t != nil && UsesAndroidGuard(t) {
			if out == nil {
				out = make(map[string]string)
			}
			out[name] = value
		}
	}
	return out
}

// AndroidDrift returns the per-tool evidence drift between the lock snapshot
// and the current facts, keyed by tool name with a named detail per pin.
// Report paths (status, audit) refuse only the affected pins and keep
// reporting the rest; execution paths use ValidateAndroid to refuse the run.
// Older locks remain readable without this metadata.
func (l *Lock) AndroidDrift(s *config.Schema, f *platform.Facts) map[string]string {
	if l == nil || l.Version != CurrentVersion || s == nil {
		return nil
	}
	current := SnapshotAndroid(s, f)
	var drift map[string]string
	for name := range s.Tools {
		if l.AndroidFacts[name] != current[name] {
			if drift == nil {
				drift = make(map[string]string)
			}
			drift[name] = fmt.Sprintf("lock: tool %q is_android evidence changed (locked %q, current %q, empty means unrecorded); run a full depengine update", name, l.AndroidFacts[name], current[name])
		}
	}
	return drift
}

// ValidateAndroid checks the selected scope before a target exclusion can
// bypass frozen coverage. Older locks remain readable without this metadata.
func (l *Lock) ValidateAndroid(s *config.Schema, f *platform.Facts) error {
	drift := l.AndroidDrift(s, f)
	if len(drift) == 0 {
		return nil
	}
	names := make([]string, 0, len(drift))
	for name := range drift {
		names = append(names, name)
	}
	sort.Strings(names)
	return errors.New(drift[names[0]])
}
