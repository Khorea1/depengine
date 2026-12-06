package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/validate"
)

// schemaCandidateNames are the filenames auto-detected as a project schema,
// in priority order. Keep this in sync with docs/*.md mentions of
// auto-detection.
var schemaCandidateNames = []string{config.DefaultSchemaFilename, "depengine.toml", "depends.toml"}

type schemaDiscovery struct {
	Selected string
	Found    []string
}

// discoverDefaultSchema is deliberately side-effect-free. Command
// construction calls it to choose a default value; presentation of ambiguity
// happens only when a schema-consuming command is actually invoked.
func discoverDefaultSchema() schemaDiscovery {
	var found []string
	for _, c := range schemaCandidateNames {
		if _, err := os.Stat(c); err == nil {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return schemaDiscovery{Selected: config.DefaultSchemaFilename}
	}
	return schemaDiscovery{Selected: found[0], Found: found}
}

func defaultSchemaPath() string {
	return discoverDefaultSchema().Selected
}

type loadedProject struct {
	Schema        *config.Schema
	Facts         *platform.Facts
	Clan          string
	SchemaPath    string
	ManifestPath  string
	ManifestCount int
	ManifestAuto  bool
	CatalogRoots  []string
	CatalogCount  int
	Warnings      []config.LayerWarning
}

type projectLoadOptions struct {
	ManifestPath      string
	ManifestAuto      bool
	Provenance        bool
	WarningTool       string
	Catalog           *config.Catalog
	OptionalSelection *config.OptionalSelection
}

// resolveSchemaFilePath resolves the exact schema file consumed by project
// commands. Directory inputs retain the historical <dir>/schema.toml rule,
// while every successful result is clean and absolute for state/lock identity.
func resolveSchemaFilePath(input string) (string, error) {
	if input == "" {
		return "", schemaNotFound(config.DefaultSchemaFilename)
	}
	candidate := input
	info, err := os.Stat(candidate) // #nosec G703 -- resolving the operator-supplied schema path is the function's purpose.
	if err == nil && info.IsDir() {
		candidate = filepath.Join(candidate, config.DefaultSchemaFilename)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	info, err = os.Stat(abs) // #nosec G703 -- the operator-selected schema path is the function's input.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", schemaNotFound(candidate)
		}
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("schema path %s is a directory", abs)
	}
	return abs, nil
}

// loadProject is the single fact-aware project loading pipeline. Project and
// manifest are expanded with the same host map and validation runs exactly
// once against the final merged schema.
func loadProject(schemaPath string, opts projectLoadOptions) (*loadedProject, error) {
	resolvedSchema, err := resolveSchemaFilePath(schemaPath)
	if err != nil {
		return nil, err
	}
	log.Default.Debug("loading schema", "path", resolvedSchema)

	facts, err := platform.GatherFacts(run.OSExecRunner{})
	if err != nil {
		return nil, err
	}
	clan := platform.ResolveFamily(facts)
	factMap := config.BuildMap(facts, clan)

	schema, err := config.ParseProjectSchema(resolvedSchema, factMap)
	if err != nil {
		return nil, err
	}

	var manifest *config.Schema
	if opts.ManifestPath != "" {
		manifest, err = config.ParseManifest(opts.ManifestPath, factMap)
		if err != nil {
			return nil, err
		}
	}

	resolution, err := config.ResolveLayersWithOptional(schema, manifest, opts.Catalog, factMap, opts.Provenance, opts.OptionalSelection)
	if err != nil {
		return nil, err
	}
	schema = resolution.Schema

	if err := config.ValidateEffectiveIntegrity(schema); err != nil {
		return nil, err
	}

	vr := validate.ValidateSchema(schema, exec.RegisteredKinds())
	if vr.HasErrors() {
		for _, validationErr := range vr.Errors {
			log.Default.Error(validationErr.Error())
		}
		return nil, &config.ParseSchemaError{Err: errors.New("schema validation failed")}
	}
	for _, warning := range vr.Warnings {
		if opts.WarningTool != "" && warning.Field != "tools."+opts.WarningTool && !strings.HasPrefix(warning.Field, "tools."+opts.WarningTool+".") {
			continue
		}
		log.Default.Warn(warning.Error())
	}

	return &loadedProject{
		Schema:        schema,
		Facts:         facts,
		Clan:          clan,
		SchemaPath:    resolvedSchema,
		ManifestPath:  opts.ManifestPath,
		ManifestCount: resolution.ManifestCount,
		ManifestAuto:  opts.ManifestAuto,
		CatalogRoots:  opts.Catalog.Sources(),
		CatalogCount:  resolution.CatalogCount,
		Warnings:      resolution.Warnings,
	}, nil
}

func (project *loadedProject) presentWarnings(tool string) {
	for _, warning := range project.Warnings {
		if tool != "" && warning.Tool != tool {
			continue
		}
		log.Default.Warn((validate.ValidationError{
			Code:    validate.WarnInertTool,
			Field:   "tools." + warning.Tool,
			Message: warning.Message,
		}).Error())
	}
}

// loadSchema preserves the older tuple API for call sites that only need a
// schema, while delegating to the canonical project loader.
func loadSchema(path string) (*config.Schema, string, *platform.Facts, error) {
	project, err := loadProject(path, projectLoadOptions{})
	if err != nil {
		return nil, "", nil, err
	}
	project.presentWarnings("")
	return project.Schema, project.Clan, project.Facts, nil
}

// newProjectExecutor wires the host-specific adapters and selection policy
// consistently for install-adjacent read-only operations.
func newProjectExecutor(schema *config.Schema, clan string, facts *platform.Facts, rn run.Runner) *exec.Executor {
	executor := exec.New()
	exec.WithRunner(rn)(executor)
	exec.WithFacts(facts)(executor)
	if schema != nil {
		exec.WithDefaultMethodOrder(schema.Defaults.MethodOrder)(executor)
		adapters := []exec.AdapterV2{exec.NewNativeAdapter(clan)}
		if helper := schema.Defaults.AurHelper; helper != "" {
			adapters = append(adapters, ecosystem.NewAURAdapter(helper))
		}
		exec.WithAdapters(adapters...)(executor)
	} else {
		exec.WithAdapters(exec.NewNativeAdapter(clan))(executor)
	}
	return executor
}
