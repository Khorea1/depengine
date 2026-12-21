package lock

import (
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

// ValidateAndroid checks the selected scope before a target exclusion can
// bypass frozen coverage. Older locks remain readable without this metadata.
func (l *Lock) ValidateAndroid(s *config.Schema, f *platform.Facts) error {
	if l.Version != CurrentVersion {
		return nil
	}
	current := SnapshotAndroid(s, f)
	var changed []string
	for name := range s.Tools {
		if l.AndroidFacts[name] != current[name] {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	name := changed[0]
	return fmt.Errorf("lock: tool %q is_android evidence changed (locked %q, current %q, empty means unrecorded); run a full depengine update", name, l.AndroidFacts[name], current[name])
}
