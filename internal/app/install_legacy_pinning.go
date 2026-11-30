package app

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
)

// newLegacyCandidateApplier overlays existing v1 pins on the host-specialized
// candidate. No new selector is resolved, and the lock remains read-only.
func newLegacyCandidateApplier(lk *lock.Lock) func(context.Context, *config.Tool, *config.MethodCandidate, *config.MethodCandidate) (*config.MethodCandidate, error) {
	return func(ctx context.Context, tool *config.Tool, declared, effective *config.MethodCandidate) (*config.MethodCandidate, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if declared.DeclaredCandidate != nil {
			declared = declared.DeclaredCandidate
		}
		idx, ordinal := -1, 0
		for i, candidate := range tool.Methods {
			if candidate == declared {
				idx = i
				break
			}
			if candidate.Kind == declared.Kind {
				ordinal++
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("lock: candidate not declared for %q", tool.Name)
		}
		key := fmt.Sprintf("%s/%s/%d", tool.Name, declared.Kind, ordinal)
		pin, ok := lk.Tools[key]
		if !ok {
			return effective, nil
		}
		// Preserve the original kind index and full tool metadata, while
		// concretizing only a private effective candidate.
		candidate := *effective
		candidate.Config = maps.Clone(effective.Config)
		candidate.DeclaredCandidate = declared
		privateTool := *tool
		privateTool.Methods = slices.Clone(tool.Methods)
		privateTool.Methods[idx] = &candidate
		schema := &config.Schema{Tools: map[string]*config.Tool{tool.Name: &privateTool}}
		// Apply only the existing pin to the effective candidate (including a
		// host distribution copy).
		lock.ApplyLegacyV1(schema, &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{key: pin}})
		return &candidate, nil
	}
}
