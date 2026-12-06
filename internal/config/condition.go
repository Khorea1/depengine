package config

import (
	"github.com/Khorea1/depengine/internal/hostcond"
	"github.com/Khorea1/depengine/internal/log"
)

// Condition is the parsed form of `when = { ... }`. The representation lives
// in hostcond so config, plan, and exec share identical matching semantics.
type Condition = hostcond.Condition

func parseBoolPtr(v any) *bool {
	b, ok := v.(bool)
	if !ok {
		return nil
	}
	return &b
}

func parseCondition(raw any) *Condition {
	rm, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	cond := &Condition{}
	if invalidKeys := decodeStructFields(cond, rm); len(invalidKeys) > 0 {
		log.Default.Debug("parseCondition: ignoring unknown keys", "keys", invalidKeys)
	}
	if cond.IsZero() {
		return nil
	}
	return cond
}
