package app

import (
	"fmt"
	"log/slog"
	"maps"
	"os"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

// repinInput carries the already-loaded update state a repin needs. The
// caller holds the host mutation guard and the per-lock transaction, exactly
// as for a resolving update, so repin cannot race an install or an update
// writing the same lock.
type repinInput struct {
	opts               updateOptions
	lg                 *slog.Logger
	lockPath           string
	fullSchema         config.Schema
	fullInstallTools   map[string]*config.Tool
	clan               string
	facts              *platform.Facts
	projectionCoverage []string
	methodsHash        map[string]string
	sourceHash         map[string]string
	digests            map[string]string
	previous           *lock.Lock
	previousDocument   plan.LockDocument
}

// repinChange names the intent-metadata classes that drifted for one tool.
type repinChange struct {
	Tool    string   `json:"tool"`
	Changed []string `json:"changed"`
}

// runRepin implements `depengine update --repin`: rebind the lock's intent
// metadata (methods/source hashes, recipe digests, retention proofs) to the
// current declaration while keeping every pinned identity byte-identical.
//
// A resolving update re-resolves mutable selectors, so accepting a
// declaration change that does not change the resolved identity — a recipe
// edit, a fallback added behind the selected candidate, a method relabel —
// could silently move pins to newer versions. Repin is the assisted
// acceptance path for that case: it resolves nothing, probes no adapter and
// touches no network. For each pinned tool it proves statically that the
// current declaration still selects the pinned candidate and states no
// literal that contradicts the pin (plan.VerifyLockIntent); declaration
// detail behind the selected candidate is what the operator accepts by
// running the command, and the refreshed retention hash records it.
//
// Repin is all-or-nothing and whole-schema: any tool it cannot prove, any
// coverage change and any target drift refuse the whole operation and leave
// the lock untouched, with a full update as the named alternative. Lock v1
// is never repinned; it stays compatibility-only until its retirement
// window is announced.
func runRepin(in repinInput) error {
	quiet := *in.opts.quiet
	if *in.opts.profile != "" || *in.opts.prune {
		in.lg.Error("repin is whole-schema and cannot combine with --profile or --prune", "hint", "run 'depengine update --repin' without them, or a full 'depengine update'")
		return exitWithCode(2)
	}
	if in.previous == nil || in.previous.Version != lock.CurrentVersion {
		in.lg.Error("repin requires a readable v2 lock", "hint", "run 'depengine update' without --repin to resolve and write one")
		return exitWithCode(2)
	}
	if drift := in.previous.ValidateAndroid(&in.fullSchema, in.facts); drift != nil {
		in.lg.Error("repin refused: lock target changed", "error", drift, "hint", "run a full 'depengine update' for this target")
		return exitWithCode(2)
	}
	document, err := proveRepinCoverage(in, in.previousDocument)
	if err != nil {
		in.lg.Error("repin refused", "error", err, "hint", "run a full 'depengine update' to accept this change")
		return exitWithCode(2)
	}
	retention, err := snapshotRetention(updateLockInput{
		fullSchema: in.fullSchema, fullInstallTools: in.fullInstallTools,
		clan: in.clan, facts: in.facts,
	}, document)
	if err != nil {
		in.lg.Error("repin refused", "error", err, "hint", "run a full 'depengine update' to accept this change")
		return exitWithCode(2)
	}
	changes := repinChanges(in, retention)
	droppedLegacy := len(in.previous.Tools) > 0
	c := newCLIStyle(os.Stderr)
	pinned := 0
	for _, entry := range document.Entries {
		if entry.Stability == plan.LockImmutable {
			pinned++
		}
	}
	if len(changes) == 0 && !droppedLegacy {
		if !quiet {
			c.arrow("lock already matches the declaration; %d pins unchanged in %s", pinned, in.lockPath)
		}
		return writeRepinReport(in, document, changes, *in.opts.dryRun)
	}
	if *in.opts.dryRun {
		if !quiet {
			c.arrow("would repin %d tool(s) in %s; %d pins unchanged", len(changes), in.lockPath, pinned)
			for _, change := range changes {
				fmt.Fprintf(os.Stderr, "  %s  → %s\n", change.Tool, c.cyan(strings.Join(change.Changed, ", ")))
			}
			if droppedLegacy {
				fmt.Fprintln(os.Stderr, "  legacy v1 pin payload would be dropped")
			}
		}
		return writeRepinReport(in, document, changes, true)
	}
	rebound := *in.previous
	rebound.Tools = nil
	rebound.MethodsHash = maps.Clone(in.methodsHash)
	rebound.SourceHash = maps.Clone(in.sourceHash)
	if err := rebound.SetRecipeDigests(in.digests); err != nil {
		in.lg.Error("repin refused", "error", err)
		return exitWithCode(2)
	}
	rebound.RetentionHash = retention
	// AndroidFacts are deliberately untouched, and the projection keeps
	// every pinned identity: only the declaration-form bit (Candidate
	// .Explicit) is rebound to the accepted declaration, so a shorthand
	// candidate materialized as explicit (or the reverse) does not leave a
	// projection frozen install then refuses.
	if err := rebound.SetProjection(document); err != nil {
		in.lg.Error("repin refused", "error", err)
		return exitWithCode(2)
	}
	if err := lock.Save(in.lockPath, &rebound); err != nil {
		in.lg.Error("save lock", "error", err)
		return exitWithCode(1)
	}
	recordCommandJournal("update", state.JournalUpdated, &in.fullSchema, "repin")
	if !quiet {
		c.arrow("repinned %d tool(s) in %s; %d pins unchanged", len(changes), in.lockPath, pinned)
		for _, change := range changes {
			fmt.Fprintf(os.Stderr, "  %s  → %s\n", change.Tool, c.cyan(strings.Join(change.Changed, ", ")))
		}
		if droppedLegacy {
			fmt.Fprintln(os.Stderr, "  legacy v1 pin payload dropped")
		}
		printNextStep(c, quiet, *in.opts.json, "run 'depengine install --frozen-lockfile' to apply the same pins against the accepted declaration")
	}
	return writeRepinReport(in, document, changes, false)
}

// proveRepinCoverage proves the pinned projection still covers exactly the
// executable target and that no current declaration contradicts its pin. It
// returns the projection with each entry's declaration-form bit rebound to
// the current declaration; pinned identities are untouched.
func proveRepinCoverage(in repinInput, document plan.LockDocument) (plan.LockDocument, error) {
	ex := newProjectExecutor(&in.fullSchema, in.clan, in.facts, run.OSExecRunner{})
	projected := make(map[string]plan.LockProjection, len(document.Entries))
	for _, entry := range document.Entries {
		projected[entry.Tool.Name] = entry
	}
	rebound := document
	rebound.Entries = append([]plan.LockProjection(nil), document.Entries...)
	for _, name := range in.projectionCoverage {
		tool := in.fullInstallTools[name]
		entry, pinned := projected[name]
		decision := ex.TargetDecision(tool, in.clan)
		if decision.Err != nil {
			return plan.LockDocument{}, fmt.Errorf("tool %q: %w", name, decision.Err)
		}
		switch {
		case decision.Applies && !pinned:
			return plan.LockDocument{}, fmt.Errorf("tool %q applies to this target but is not in the lock projection", name)
		case !decision.Applies && pinned:
			return plan.LockDocument{}, fmt.Errorf("tool %q no longer applies to this target but is pinned in the lock", name)
		case !decision.Applies:
			continue
		}
		selected, err := ex.StaticLockCandidate(tool, in.clan)
		if err != nil {
			return plan.LockDocument{}, fmt.Errorf("tool %q: %w", name, err)
		}
		if err := plan.VerifyLockIntent(entry, selected.Plan); err != nil {
			return plan.LockDocument{}, fmt.Errorf("tool %q: %w", name, err)
		}
		for i := range rebound.Entries {
			if rebound.Entries[i].Tool.Name == name {
				rebound.Entries[i].Candidate.Explicit = selected.Plan.Candidate.Explicit
			}
		}
		delete(projected, name)
	}
	if len(projected) > 0 {
		names := make([]string, 0, len(projected))
		for name := range projected {
			names = append(names, name)
		}
		sort.Strings(names)
		return plan.LockDocument{}, fmt.Errorf("tool %q is pinned in the lock but no longer in the effective schema", names[0])
	}
	return rebound, nil
}

// repinChanges diffs stored intent metadata against the current declaration,
// per tool, in stable order. Retention drift alone still counts: it records
// declaration detail behind the selected candidate that the operator is
// accepting.
func repinChanges(in repinInput, retention map[string]string) []repinChange {
	names := make(map[string]struct{})
	for name := range in.methodsHash {
		names[name] = struct{}{}
	}
	for name := range in.previous.MethodsHash {
		names[name] = struct{}{}
	}
	for name := range in.digests {
		names[name] = struct{}{}
	}
	for name := range in.previous.RecipeDigest {
		names[name] = struct{}{}
	}
	for name := range retention {
		names[name] = struct{}{}
	}
	for name := range in.previous.RetentionHash {
		names[name] = struct{}{}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	var changes []repinChange
	for _, name := range sorted {
		var changed []string
		if in.previous.MethodsHash[name] != in.methodsHash[name] {
			changed = append(changed, "methods")
		}
		if sourceHashDrifted(in.previous.SourceHash, in.sourceHash, name) {
			changed = append(changed, "sources")
		}
		if in.previous.RecipeDigest[name] != in.digests[name] {
			changed = append(changed, "recipe_digest")
		}
		if in.previous.RetentionHash[name] != retention[name] {
			changed = append(changed, "retention")
		}
		if len(changed) > 0 {
			changes = append(changes, repinChange{Tool: name, Changed: changed})
		}
	}
	return changes
}

func sourceHashDrifted(previous, current map[string]string, tool string) bool {
	for key, hash := range current {
		if lockCandidateToolName(key) == tool && previous[key] != hash {
			return true
		}
	}
	for key := range previous {
		if lockCandidateToolName(key) == tool {
			if _, exists := current[key]; !exists {
				return true
			}
		}
	}
	return false
}

// writeRepinReport emits the machine report for a repin in the update
// envelope, extended with the per-tool metadata classes that were rebound.
func writeRepinReport(in repinInput, document plan.LockDocument, changes []repinChange, dryRun bool) error {
	if !*in.opts.json {
		return nil
	}
	report := buildUpdateMachineReport(in.lockPath, document, dryRun, nil)
	report.Repin = true
	report.RepinnedTools = changes
	if report.RepinnedTools == nil {
		report.RepinnedTools = []repinChange{}
	}
	if err := writeMachineOutput(os.Stdout, "update", report); err != nil {
		return exitWithCode(3)
	}
	return nil
}
