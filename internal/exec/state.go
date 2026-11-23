package exec

import (
	"context"
	"fmt"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
)

// Versioner is an optional adapter interface for reporting the installed
// version while state is persisted.
type Versioner interface {
	AdapterV2
	InstalledVersion(ctx context.Context, rn run.Runner, tool *config.Tool, method *config.MethodCandidate) (string, error)
}

const versionProbeTimeout = 15 * time.Second

func (ex *Executor) installedVersion(ctx context.Context, tool *config.Tool, result ToolResult) string {
	if ctx.Err() != nil {
		return ""
	}
	adapter := ex.LookupAdapter(result.MethodKind)
	versioner, ok := adapter.(Versioner)
	if !ok {
		return ""
	}
	method := methodForResolvedTarget(&config.MethodCandidate{Kind: result.MethodKind, Config: result.Config}, result.PlanIntent)
	probeCtx, cancel := context.WithTimeout(ctx, versionProbeTimeout)
	defer cancel()
	probe := ex.probeRunner(tool.Name, result.MethodKind)
	version, err := versioner.InstalledVersion(probeCtx, probe, tool, method)
	if err != nil {
		return ""
	}
	return version
}

func (ex *Executor) prepareStateMetadata(current *depstate.State) {
	if current == nil {
		return
	}
	current.SchemaPath = ex.schemaPath
	current.SchemaModifiedAt = ex.schemaModTime.UTC().Format(time.RFC3339)
	if current.Version == 0 {
		current.Version = depstate.CurrentVersion
	}
}

func (ex *Executor) toolStateForResult(
	ctx context.Context,
	tool *config.Tool,
	result ToolResult,
	existing depstate.ToolState,
	hadExisting bool,
	rootRequested bool,
) depstate.ToolState {
	toolState := depstate.ToolState{
		Method:             result.Method,
		MethodKind:         result.MethodKind,
		Provider:           result.Provider,
		InstalledAt:        time.Now().UTC().Format(time.RFC3339),
		PostinstallDone:    result.PostinstallDone,
		DefinitionHash:     depstate.DefinitionHash(tool),
		DesiredStateHash:   depstate.DesiredStateHash(tool),
		RootRequested:      rootRequested,
		ObservedOnly:       result.Status == StatusAlready && (!hadExisting || existing.ObservedOnly),
		OwnsArchivePayload: result.OwnsArchivePayload,
		Config:             configForResolvedTarget(&config.MethodCandidate{Kind: result.MethodKind, Config: result.Config}, result.PlanIntent),
	}
	// A successful Check means depengine did not install anything during this
	// run. Preserve historical installation metadata instead of rewriting the
	// original timestamp (and completed postinstall state) as though a fresh
	// installation had occurred. The definition/config are still refreshed so
	// state tracks the currently satisfied manifest intent.
	if result.Status == StatusAlready && hadExisting {
		if existing.InstalledAt != "" {
			toolState.InstalledAt = existing.InstalledAt
		}
		toolState.PostinstallDone = existing.PostinstallDone || result.PostinstallDone
		toolState.OwnsArchivePayload = result.OwnsArchivePayload || existing.ArchivePayloadOwned()
	}
	// Direct/root intent is sticky until explicit removal/forget.
	if hadExisting && existing.RootRequested {
		toolState.RootRequested = true
	}
	if version := ex.installedVersion(ctx, tool, result); version != "" {
		toolState.Version = version
	} else if result.Status == StatusInstalled && result.PlanIntent != nil && result.PlanIntent.Identity.Version != "" {
		// Persist only the concrete version selected by resolution. Requested
		// selectors in the schema are not a substitute for resolved identity.
		toolState.Version = result.PlanIntent.Identity.Version
	} else if hadExisting {
		toolState.Version = existing.Version
	}
	// Only a real installation or commit creates an owner label. A satisfied
	// observation neither adopts a legacy record nor rewrites another project's
	// provenance, so bulk removal scoping cannot be forged by running install in
	// an unrelated project.
	if result.Status == StatusInstalled || result.InstallCommitted {
		toolState.OwnerSchemaPath = depstate.CanonicalSchemaPath(ex.schemaPath)
	} else if hadExisting {
		toolState.OwnerSchemaPath = existing.OwnerSchemaPath
	}
	return toolState
}

func (ex *Executor) writeState(ctx context.Context, schema *config.Schema, report *ExecReport) error {
	// Failed, skipped, and read-only previews must not change the provenance
	// of the host-wide state. A different schema may have written it last;
	// updating SchemaPath without a successful observation or commit would
	// falsely attribute its existing installations to this failed run.
	hasCommittedResult := false
	for _, result := range report.Tools {
		if result.Status == StatusInstalled || result.Status == StatusAlready || result.InstallCommitted {
			hasCommittedResult = true
			break
		}
	}
	if ex.schemaPath == "" {
		ex.logWarn(ctx, "state not persisted: no schema path configured (install may not be trackable)")
		return nil
	}
	lockedState, err := depstate.LoadLockedContext(context.WithoutCancel(ctx))
	if err != nil {
		return fmt.Errorf("state lock failed: %w", err)
	}
	defer func() { _ = lockedState.Close() }()

	current := lockedState.State()
	if hasCommittedResult {
		ex.prepareStateMetadata(current)
	}
	if current.Tools == nil {
		current.Tools = make(map[string]depstate.ToolState, len(report.Tools))
	}
	for _, result := range report.Tools {
		if result.Status != StatusInstalled && result.Status != StatusAlready && !result.InstallCommitted {
			continue
		}
		tool, ok := schema.Tools[result.Tool]
		if !ok {
			continue
		}
		existing, hadExisting := current.Tools[result.Tool]
		if hadExisting && existing.ObservedOnly && (result.Status != StatusAlready || result.InstallCommitted) {
			return fmt.Errorf("cannot promote observed-only tool %q to a managed installation; inspect and forget the external observation first", result.Tool)
		}
		current.Tools[result.Tool] = ex.toolStateForResult(ctx, tool, result, existing, hadExisting, !tool.DependencyOnly)
		// Commit ordinary installation identity and release its entry marker
		// in the SAME atomic state write. A crash before this Save keeps the
		// marker, preventing implicit adoption of an incomplete install.
		if attempt, pending := current.InstallAttempts[result.Tool]; pending && result.InstallCommitted {
			if attempt.Method != result.Method || attempt.MethodKind != result.MethodKind {
				return fmt.Errorf("unresolved install attempt for %s has a different method identity", result.Tool)
			}
			delete(current.InstallAttempts, result.Tool)
		}
		if current.Tools[result.Tool].ObservedOnly {
			continue // observing an external tool never claims resources
		}
		if len(result.ResourceUses) > 0 {
			owned, err := plan.ClaimResourceUses(current.OwnedResources, result.Tool, result.ResourceUses)
			if err != nil {
				return fmt.Errorf("claim resources for %s: %w", result.Tool, err)
			}
			current.OwnedResources = owned
		}
	}
	if err := ex.claimSchemaDependencyResources(current, schema, report); err != nil {
		return err
	}
	if err := lockedState.Save(); err != nil {
		return fmt.Errorf("state save failed: %w", err)
	}
	// Publish this root's resources for cross-root removal checks. Failures are
	// advisory: the registry is coordination evidence, not ownership, and a
	// missing entry never authorizes a removal.
	if err := depstate.RecordHostRoot(lockedState.State()); err != nil {
		ex.logWarn(ctx, "host registry", "error", err)
	}
	return nil
}

func (ex *Executor) claimSchemaDependencyResources(current *depstate.State, schema *config.Schema, report *ExecReport) error {
	committed := make(map[string]ToolResult, len(report.Tools))
	for _, result := range report.Tools {
		if result.Status == StatusInstalled || result.Status == StatusAlready || result.InstallCommitted {
			committed[result.Tool] = result
		}
	}

	for ownerName, ownerResult := range committed {
		if current.Tools[ownerName].ObservedOnly {
			continue // external observations are not resource owners
		}
		owner := schema.Tools[ownerName]
		if owner == nil {
			continue
		}
		for _, dependencyName := range owner.EffectiveRequires(ex.facts) {
			dependencyState, tracked := current.Tools[dependencyName]
			if !tracked || dependencyState.ObservedOnly {
				// Virtual or externally observed dependencies are not owned resources.
				continue
			}
			resource, err := plan.PrerequisiteResource(dependencyName)
			if err != nil {
				return fmt.Errorf("claim dependency %s for %s: %w", dependencyName, ownerName, err)
			}
			dependencyResult, ran := committed[dependencyName]
			created := ran && (dependencyResult.Status == StatusInstalled || dependencyResult.InstallCommitted)
			owned, err := plan.ClaimResourceUses(current.OwnedResources, ownerName, []plan.ResourceUse{{
				Resource: resource,
				Created:  created,
			}})
			if err != nil {
				return fmt.Errorf("claim dependency resource %s for %s: %w", dependencyName, ownerResult.Tool, err)
			}
			current.OwnedResources = owned
		}
	}
	return nil
}
