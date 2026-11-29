package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/run"
)

// newLegacyCandidatePinner resolves only reached candidates. The caller holds
// the lockfile transaction for the entire run; this mutex serializes in-process
// pin merges and publication when tools execute concurrently.
func newLegacyCandidatePinner(lk *lock.Lock, path string, dryRun bool, rn run.Runner) func(context.Context, *config.Tool, *config.MethodCandidate, *config.MethodCandidate) (*config.MethodCandidate, error) {
	var mu sync.Mutex
	return func(ctx context.Context, tool *config.Tool, declared, effective *config.MethodCandidate) (*config.MethodCandidate, error) {
		mu.Lock()
		defer mu.Unlock()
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
		// Preserve the original kind index and full tool metadata, while
		// concretizing only a private effective candidate.
		candidate := *effective
		candidate.Config = maps.Clone(effective.Config)
		candidate.DeclaredCandidate = declared
		privateTool := *tool
		privateTool.Methods = slices.Clone(tool.Methods)
		privateTool.Methods[idx] = &candidate
		schema := &config.Schema{Tools: map[string]*config.Tool{tool.Name: &privateTool}}
		// Apply existing pins to the effective candidate (including a host
		// distribution copy) before resolving any missing selector.
		lock.ApplyLegacyV1(schema, &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{key: lk.Tools[key]}})
		fresh, err := lock.ResolveLegacyV1Candidate(ctx, schema, rn, key)
		if err != nil {
			return nil, err
		}
		merged, err := mergeInstallLock(lk, fresh)
		if err != nil {
			return nil, err
		}
		lock.ApplyLegacyV1(schema, &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{key: merged.Tools[key]}})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !dryRun {
			if err := lock.Save(path, merged); err != nil {
				return nil, fmt.Errorf("persist candidate %q before effects: %w", key, err)
			}
		}
		*lk = *merged
		return &candidate, nil
	}
}
