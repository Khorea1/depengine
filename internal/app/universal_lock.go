package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
)

// resolveUniversalLockDocument uses the executor's read-only plan resolution
// path. It never invokes an installer and only returns a persistable projection
// with exact coverage of expectedTools; unresolvable identities or incomplete
// retained coverage fail closed. Entries are immutable pins where the selected
// method exposes concrete identity, and delegated declarations where the method
// keeps ownership of version selection.
//
// A tool whose every declared method is excluded by its own target conditions
// (when, capability, or distribution) is omitted from both projection and
// coverage. Install skips it by the same rules, so it needs no entry. That
// is the only omission this function performs; a host that merely lacks an
// adapter or an applicable package remains a hard failure.
//
// previousDocument is the already-decoded projection of previous. Callers that
// hold a readable v2 lock decode it once and pass it here, so the same document
// is not decoded again for retention and checksum carry-forward.
// universalLockInput is the resolved input for one lock projection pass.
type universalLockInput struct {
	schema           *config.Schema
	clan             string
	facts            *platform.Facts
	schemaPath       string
	logger           *slog.Logger
	previous         *lock.Lock
	previousDocument plan.LockDocument
	expectedTools    []string
	coverageTools    map[string]*config.Tool // full install closure before profile filtering
	methodsHash      map[string]string
}

func resolveUniversalLockDocument(ctx context.Context, opts universalLockInput) (plan.LockDocument, error) {
	if opts.schema == nil {
		return plan.LockDocument{}, fmt.Errorf("universal lock: schema is required")
	}
	resolver := newInstallExecutor(installPlan{schema: opts.schemaPath, dryRun: true}, opts.schema, opts.clan, opts.facts, time.Time{}, opts.logger)
	names := make([]string, 0, len(opts.schema.Tools))
	for name := range opts.schema.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	resolvedPlans := make([]plan.ResolvedInstallPlan, 0, len(names))
	coveredNames := make(map[string]struct{}, len(names))
	// inapplicable tools are excluded from the projection: install skips them
	// by the same target rules, so no entry can ever be consumed.
	inapplicable := make(map[string]struct{})
	expectedNames := make(map[string]struct{}, len(opts.expectedTools))
	for _, name := range opts.expectedTools {
		expectedNames[name] = struct{}{}
	}
	for _, name := range names {
		tool := opts.schema.Tools[name]
		if tool == nil || len(tool.Methods) == 0 {
			continue
		}
		selected, err := resolver.ResolveLockCandidate(ctx, tool, opts.clan)
		if err != nil {
			if errors.Is(err, exec.ErrToolNotApplicable) {
				inapplicable[name] = struct{}{}
				opts.logger.Info("lock: tool does not apply to this target; omitted from projection", "tool", name, "reason", err)
				continue
			}
			return plan.LockDocument{}, fmt.Errorf("universal lock: %w: no resolvable install candidate for tool %q: %w", plan.ErrLockUnavailable, name, err)
		}
		resolved := selected.Plan.Clone()
		carryForwardArtifactIntegrity(&resolved, opts.previous, opts.previousDocument)
		// A checksum already carried forward from an identical artifact is
		// authoritative; only a still-deferred one needs published metadata.
		if err := resolver.MaterializeIntegrity(ctx, selected.Method, &resolved); err != nil {
			return plan.LockDocument{}, fmt.Errorf("universal lock: materialize artifact integrity for tool %q: %w", name, err)
		}
		resolvedPlans = append(resolvedPlans, resolved)
		coveredNames[name] = struct{}{}
	}
	if opts.previous != nil && opts.previous.Version == lock.CurrentVersion {
		for _, entry := range opts.previousDocument.Entries {
			if _, expected := expectedNames[entry.Tool.Name]; !expected {
				continue
			}
			if _, replaced := coveredNames[entry.Tool.Name]; replaced {
				continue
			}
			if _, skip := inapplicable[entry.Tool.Name]; skip {
				continue
			}
			if err := entry.RequirePersistable(); err != nil {
				return plan.LockDocument{}, fmt.Errorf("universal lock: retained tool %q: %w", entry.Tool.Name, err)
			}
			coveredNames[entry.Tool.Name] = struct{}{}
			resolvedPlans = append(resolvedPlans, plan.ResolvedInstallPlan{
				Version:       plan.CurrentVersion,
				Tool:          entry.Tool,
				Candidate:     entry.Candidate,
				LockDelegated: entry.Stability == plan.LockDelegated,
				Identity: plan.ResolvedIdentity{
					Package: entry.Identity.Package, RequestedVersion: entry.RequestedIntent,
					Version: entry.Identity.Version, Revision: entry.Identity.Revision,
					Digest: entry.Identity.Digest, Source: entry.Identity.Source,
					Registry: entry.Identity.Registry, Scope: entry.Identity.Scope,
					Architecture: entry.Identity.Architecture, Platform: entry.Identity.Platform,
					Environment: entry.Identity.Environment,
				},
				Artifacts: lockedArtifacts(entry.Identity.Artifacts),
				Sources:   lockedSources(entry.Identity.Sources),
			})
		}
	}
	// Outside a partial refresh, keep existing pins. For an uncovered
	// name, only a static target exclusion can excuse a missing pin.
	// Never resolve a source or probe an adapter to decide coverage.
	for _, name := range opts.expectedTools {
		tool := opts.coverageTools[name]
		if tool == nil || opts.schema.Tools[name] != nil {
			continue
		}
		if _, covered := coveredNames[name]; covered {
			continue
		}
		applies, err := resolver.LockToolApplies(tool, opts.clan)
		if err != nil {
			return plan.LockDocument{}, fmt.Errorf("universal lock: check applicability of %q: %w", name, err)
		}
		if !applies {
			inapplicable[name] = struct{}{}
		}
	}
	document, err := plan.BuildLockDocument(resolvedPlans)
	if err != nil {
		return plan.LockDocument{}, fmt.Errorf("universal lock: %w", err)
	}
	coverage := opts.expectedTools
	if len(inapplicable) > 0 {
		coverage = make([]string, 0, len(opts.expectedTools)-len(inapplicable))
		for _, name := range opts.expectedTools {
			if _, skip := inapplicable[name]; skip {
				continue
			}
			coverage = append(coverage, name)
		}
	}
	if err := document.VerifyCoverage(coverage); err != nil {
		return plan.LockDocument{}, fmt.Errorf("universal lock: incomplete install-closure coverage: %w", err)
	}
	return document, nil
}

// carryForwardArtifactIntegrity preserves only a checksum for an identical
// artifact configuration in a previous v2 projection. V1 pins lack artifact
// identity, so their checksums cannot be proven safe to reuse. Candidate
// identity is always freshly resolved.
func carryForwardArtifactIntegrity(current *plan.ResolvedInstallPlan, previous *lock.Lock, previousDocument plan.LockDocument) {
	if current == nil || previous == nil || previous.Version != lock.CurrentVersion {
		return
	}
	var prior *plan.LockProjection
	for i := range previousDocument.Entries {
		entry := &previousDocument.Entries[i]
		if entry.Tool.Name == current.Tool.Name {
			prior = entry
			break
		}
	}
	for i := range current.Artifacts {
		artifact := &current.Artifacts[i]
		if artifact.Checksum != "" && artifact.Checksum != "sha256:auto" || prior == nil {
			continue
		}
		for _, old := range prior.Identity.Artifacts {
			if old.Kind == artifact.Kind && old.URL == artifact.URL && old.LocalPath == artifact.LocalPath &&
				old.ChecksumURL == artifact.ChecksumURL && old.ChecksumFileFormat == artifact.ChecksumFileFormat &&
				old.SignatureURL == artifact.SignatureURL && old.SignaturePath == artifact.SignaturePath && old.SigningKey == artifact.SigningKey &&
				old.Checksum != "" && old.Checksum != "sha256:auto" {
				artifact.Checksum = old.Checksum
				break
			}
		}
	}
}

// universalLockIntentDrifted requires refreshed metadata for retained entries.
// A tool absent from the projection is left to the caller's coverage check.
func universalLockIntentDrifted(previous *lock.Lock, previousDocument plan.LockDocument, name string, methodsHash, sourceHash, recipeDigest map[string]string) bool {
	if previous == nil {
		return false
	}
	if _, retained := previousDocument.EntryForTool(name); !retained {
		return false
	}
	previousMethods, exists := previous.MethodsHash[name]
	if !exists || previousMethods != methodsHash[name] {
		return true
	}
	// Recipe content is part of the pinned intent: a retained entry must be
	// re-resolved when the recipe that supplied the tool changed, even if the
	// resolved method/source identity did not.
	if previous.RecipeDigest[name] != recipeDigest[name] {
		return true
	}
	for key, current := range sourceHash {
		if lockCandidateToolName(key) == name && previous.SourceHash[key] != current {
			return true
		}
	}
	for key := range previous.SourceHash {
		if lockCandidateToolName(key) == name {
			if _, exists := sourceHash[key]; !exists {
				return true
			}
		}
	}
	return false
}

// universalLockCoverageNames returns the non-virtual tools in an effective
// install closure. Virtual dependency-group tools have no selected candidate
// and therefore no lock projection entry.
func universalLockCoverageNames(tools map[string]*config.Tool) []string {
	names := make([]string, 0, len(tools))
	for name, tool := range tools {
		if tool == nil || len(tool.Methods) == 0 {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func lockedArtifacts(entries []plan.LockedArtifact) []plan.Artifact {
	artifacts := make([]plan.Artifact, len(entries))
	for i, entry := range entries {
		artifacts[i] = plan.Artifact(entry)
	}
	return artifacts
}

func lockedSources(entries []plan.LockedSource) []plan.SourceReference {
	sources := make([]plan.SourceReference, len(entries))
	for i, entry := range entries {
		sources[i] = plan.SourceReference{Role: entry.Role, Kind: entry.Kind, Name: entry.Name, URL: entry.URL, Revision: entry.Revision, Owned: entry.Owned, Trust: entry.Trust}
	}
	return sources
}
