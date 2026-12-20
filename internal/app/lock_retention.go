package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// The proof describes the full effective declaration, including fallback
// candidates. A change behind an already-selected candidate can affect a
// later replay, even when the current pinned package identity is unchanged.
func retentionHash(in updateLockInput, ex *exec.Executor, tool *config.Tool, entry plan.LockProjection) (string, error) {
	if in.facts == nil {
		return "", fmt.Errorf("snapshot retention for tool %q requires target facts", tool.Name)
	}
	facts := *in.facts
	// Preserve the legacy JSON proof for declarations independent of this fact.
	if facts.IsAndroid == nil && !lock.UsesAndroidGuard(tool) {
		facts.IsAndroid = new(false)
	}
	facts.DetectionMethod, facts.Confidence, facts.DistroName = "", "", ""
	data, err := json.Marshal(struct {
		Tool         *config.Tool
		Origin       *config.RecipeOrigin
		Provenance   []config.FieldSource
		Defaults     config.Defaults
		Selected     []*config.MethodCandidate
		Dependencies []string
		Facts        platform.Facts
		Clan         string
		Entry        plan.LockProjection
	}{
		Tool: tool, Origin: tool.Recipe, Provenance: in.fullSchema.Provenance[tool.Name],
		Defaults: in.fullSchema.Defaults, Selected: ex.SelectedMethods(tool, in.clan),
		Dependencies: tool.GraphDependencies(), Facts: facts, Clan: in.clan, Entry: entry,
	})
	if err != nil {
		return "", fmt.Errorf("snapshot retention for tool %q: %w", tool.Name, err)
	}
	return fmt.Sprintf("v1:%x", sha256.Sum256(data)), nil
}

func snapshotRetention(in updateLockInput, document plan.LockDocument) (map[string]string, error) {
	proofs := make(map[string]string, len(document.Entries))
	ex := newProjectExecutor(&in.fullSchema, in.clan, in.facts, run.OSExecRunner{})
	for _, entry := range document.Entries {
		name := entry.Tool.Name
		hash, err := retentionHash(in, ex, in.fullInstallTools[name], entry)
		if err != nil {
			return nil, err
		}
		proofs[name] = hash
	}
	return proofs, nil
}

func validateRetainedPins(in updateLockInput) error {
	if *in.opts.profile == "" {
		return nil
	}
	ex := newProjectExecutor(&in.fullSchema, in.clan, in.facts, run.OSExecRunner{})
	for _, entry := range in.previousDocument.Entries {
		name := entry.Tool.Name
		tool := in.fullInstallTools[name]
		if tool == nil || in.selected.Tools[name] != nil {
			// Removed entries are pruned by exact coverage.
			continue
		}
		decision := ex.TargetDecision(tool, in.clan)
		if decision.Err != nil {
			return retainedPinError(name, decision.Err.Error())
		}
		if !decision.Applies {
			return retainedPinError(name, fmt.Sprintf("target excluded %v", decision.Reasons))
		}
		prior := in.previous.RetentionHash[name]
		if prior == "" {
			return retainedPinError(name, "retention_proof_missing")
		}
		current, err := retentionHash(in, ex, tool, entry)
		if err != nil {
			return err
		}
		if prior != current || universalLockIntentDrifted(in.previous, in.previousDocument, name, in.methodsHash, in.sourceHash, in.digests) {
			return retainedPinError(name, "retention_intent_changed")
		}
	}
	return nil
}

func retainedPinError(name, reason string) error {
	return fmt.Errorf("cannot retain pin for %q: %s; run a full update or use a lockfile for this target", name, reason)
}
