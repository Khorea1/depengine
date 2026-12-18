package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/validate"
	"github.com/spf13/cobra"
)

type jsonOutput struct {
	Errors   []validate.ValidationError `json:"errors"`
	Warnings []validate.ValidationError `json:"warnings"`
}

// newValidateCmd builds `depengine validate`.
func newValidateCmd() *cobra.Command {
	validateSchema := new(string)
	validateManifest := new(string)
	validateNoManifest := new(bool)
	validateCheckEnv := new(bool)
	validateFormat := new(string)
	validateJSON := new(bool)
	validateStrict := new(bool)
	validateCatalog := new([]string)
	validateNoCatalog := new(bool)

	cmd := &cobra.Command{
		Use:     "validate",
		Aliases: []string{"lint"},
		Short:   ifPT("Validar projeto TOML ou Lua", "Validate a TOML or Lua project"),
		Example: `  depengine validate                     # parse and validate schema.toml
  depengine validate --schema depends.lua --manifest manifest.lua
  depengine validate --strict            # warnings become errors
  depengine validate --check-env --format json`,
		GroupID: groupInspect,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(validateFormat, validateJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runValidate(cmd.Context(), validateOptions{schema: validateSchema, manifest: validateManifest, noManifest: validateNoManifest, checkEnv: validateCheckEnv, format: validateFormat, strict: validateStrict, catalog: validateCatalog, noCatalog: validateNoCatalog})
		},
	}
	f := cmd.Flags()
	f.StringVar(validateSchema, "schema", defaultSchemaPath(), "path to project schema (.toml or .lua)")
	f.StringVar(validateManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(validateNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	f.StringArrayVar(validateCatalog, "catalog", nil, "path to a recipe catalog root (repeatable; default: platform config dir/depengine/catalog)")
	f.BoolVar(validateNoCatalog, "no-catalog", false, "disable the recipe catalog (default: auto-detect)")
	addOptionalFlags(cmd)
	f.BoolVar(validateCheckEnv, "check-env", false, "check system environment for required tools")
	f.StringVar(validateFormat, "format", "text", "output format: text or json")
	f.BoolVar(validateJSON, "json", false, "shorthand for --format=json")
	f.BoolVar(validateStrict, "strict", false, "treat warnings as errors")
	return cmd
}

// validateOptions is the resolved flag surface for `depengine validate`.
type validateOptions struct {
	schema     *string
	manifest   *string
	noManifest *bool
	checkEnv   *bool
	format     *string
	strict     *bool
	catalog    *[]string
	noCatalog  *bool
}

func runValidate(ctx context.Context, opts validateOptions) error {
	s, err := config.ParseProjectSchema(*opts.schema, map[string]string{})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return presentSchemaLoadErrorFor("validate", schemaNotFound(*opts.schema), *opts.format == "json")
		}
		var sce *config.SchemaCodeError
		if errors.As(err, &sce) && *opts.format == "json" {
			out := jsonOutput{
				Errors: []validate.ValidationError{{
					Code:    validate.ErrorCode(sce.Code),
					Field:   "tools",
					Message: sce.Msg,
				}},
			}
			if err := writeMachineOutput(os.Stdout, "validate", out); err != nil {
				fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
				return exitWithCode(3)
			}
			return exitWithCode(2)
		}
		// Fallback: plain text on stderr (existing behavior)
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}

	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}
	catalog, err := catalogFromFlags(*opts.catalog, *opts.noCatalog)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitWithCode(2)
	}
	var manifest *config.Schema
	if manifestPath != "" {
		manifest, err = config.ParseManifest(manifestPath, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error loading manifest: %v\n", err)
			return exitWithCode(2)
		}
	}
	resolution, err := config.ResolveLayersWithOptional(s, manifest, catalog, nil, false, optionalSelectionFromContext(ctx))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading configuration: %v\n", err)
		return exitWithCode(2)
	}
	s = resolution.Schema
	// Keep machine output clean even when the default embedded catalog merges
	// recipes. Stderr is often combined with stdout by CLI consumers.
	if *opts.format != "json" {
		if resolution.ManifestCount > 0 && manifestAuto {
			fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", manifestPath, resolution.ManifestCount)
		}
		if resolution.CatalogCount > 0 {
			fmt.Fprintf(os.Stderr, "  catalog: %s (%s)\n", strings.Join(catalog.Sources(), string(os.PathListSeparator)), catalogCountText(resolution.CatalogCount))
		}
	}
	if err := config.ValidateEffectiveIntegrity(s); err != nil {
		if *opts.format == "json" {
			out := jsonOutput{
				Errors: []validate.ValidationError{{
					Code:    validate.ErrInvalidChecksum,
					Field:   "tools",
					Message: err.Error(),
				}},
			}
			if err := writeMachineOutput(os.Stdout, "validate", out); err != nil {
				fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
				return exitWithCode(3)
			}
		} else {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		return exitWithCode(2)
	}

	knownKinds := exec.RegisteredKinds()
	result := validate.ValidateSchema(s, knownKinds)
	for _, warning := range resolution.Warnings {
		result.Add(validate.ValidationError{
			Code:    validate.WarnInertTool,
			Field:   "tools." + warning.Tool,
			Message: warning.Message,
		})
	}

	if *opts.checkEnv {
		envResult := validate.CheckEnv(ctx, run.OSExecRunner{})
		for _, ch := range envResult.Checks {
			if !ch.Found {
				result.Add(validate.ValidationError{
					Code:    validate.WarnEnvMissing,
					Field:   "environment",
					Message: ch.Message,
				})
			}
		}
	}

	if *opts.format == "json" {
		out := jsonOutput{
			Errors:   result.Errors,
			Warnings: result.Warnings,
		}
		if err := writeMachineOutput(os.Stdout, "validate", out); err != nil {
			fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
			return exitWithCode(3)
		}
	} else {
		c := newCLIStyle(os.Stderr)
		if len(result.Errors) == 0 && len(result.Warnings) == 0 {
			_, _ = fmt.Fprintf(c.w, "\n%s\n", c.green("✓ schema is valid"))
		} else {
			if len(result.Errors) == 0 {
				// Warnings without errors still mean the schema is usable —
				// say so explicitly instead of leaving the ✗/⚠ section as
				// the only closing signal.
				_, _ = fmt.Fprintf(c.w, "\n%s\n", c.green("✓ schema is valid"))
			}
			if len(result.Errors) > 0 {
				_, _ = fmt.Fprintf(c.w, "\n%s\n", c.red(fmt.Sprintf("✗ %d error(s)", len(result.Errors))))
				for _, e := range result.Errors {
					// [E_CODE] field — message; the code is what to grep for,
					// the field is where to fix.
					_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.red(string(e.Code)), c.dim(e.Field+":"), e.Message)
				}
			}
			if len(result.Warnings) > 0 {
				_, _ = fmt.Fprintf(c.w, "\n%s\n", c.yellow(fmt.Sprintf("⚠ %d warning(s)", len(result.Warnings))))
				for _, w := range result.Warnings {
					_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.yellow(string(w.Code)), c.dim(w.Field+":"), w.Message)
				}
			}
		}
	}

	exitCode := 0
	if result.HasErrors() {
		exitCode = 2
	} else if *opts.strict && len(result.Warnings) > 0 {
		exitCode = 1
	}
	if exitCode == 0 {
		return nil
	}
	return exitWithCode(exitCode)
}

// newCheckCmd builds `depengine check`.
func newCheckCmd() *cobra.Command {
	checkSchema := new(string)
	checkManifest := new(string)
	checkNoManifest := new(bool)
	checkJSON := new(bool)
	checkFormat := new(string)
	checkLive := new(bool)
	checkCatalog := new([]string)
	checkNoCatalog := new(bool)

	cmd := &cobra.Command{
		Use:   "check <tool>",
		Short: ifPT("Verificar se uma ferramenta atende ao estado desejado", "Check whether a tool satisfies desired state"),
		Long:  ifPT("Reconcilia a identidade observada no host com o plano resolvido. Só 'satisfied' retorna sucesso; absent, drifted, unknown e broken retornam código de falha.", "Reconciles observed host identity with the resolved plan. Only 'satisfied' exits successfully; absent, drifted, unknown, and broken return a failure code."),
		Example: `  depengine check nvim                 # compare desired state with the host
  depengine check nvim --live --json   # probe through the adapter`,
		GroupID: groupInspect,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(checkFormat, checkJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			catalog, err := catalogFromCommand(cmd)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			return runCheck(cmd.Context(), checkOptions{toolName: args[0], schema: checkSchema, manifest: checkManifest, noManifest: checkNoManifest, format: checkFormat, live: checkLive, catalog: catalog})
		},
	}
	f := cmd.Flags()
	f.StringVar(checkSchema, "schema", defaultSchemaPath(), "path to project schema (.toml or .lua)")
	f.StringVar(checkManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(checkNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	addCatalogFlags(cmd, checkCatalog, checkNoCatalog)
	addOptionalFlags(cmd)
	f.BoolVar(checkJSON, "json", false, "shorthand for --format=json")
	f.StringVar(checkFormat, "format", "text", "output format: text or json")
	f.BoolVar(checkLive, "live", false, "check via adapter (may run subprocesses)")
	return cmd
}

type checkOutput struct {
	Tool         string                  `json:"tool"`
	Method       string                  `json:"method,omitempty"`
	Status       plan.VerificationState  `json:"status"`
	Verification plan.VerificationResult `json:"verification"`
}

// checkOptions is the resolved flag surface for `depengine check`.
type checkOptions struct {
	toolName   string
	schema     *string
	manifest   *string
	noManifest *bool
	format     *string
	live       *bool
	catalog    *config.Catalog
}

// runCheck reports whether a single tool satisfies its resolved desired state.
func runCheck(ctx context.Context, opts checkOptions) error {
	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}

	useJSON := *opts.format == "json"
	project, err := loadProject(*opts.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: manifestPath, ManifestAuto: manifestAuto, Provenance: true, Catalog: opts.catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("check", err, useJSON)
	}
	project.presentWarnings("")
	*opts.schema = project.SchemaPath
	s, clan, facts, manifestCount := project.Schema, project.Clan, project.Facts, project.ManifestCount
	if manifestAuto && manifestCount > 0 {
		fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", manifestPath, manifestCount)
	}
	if project.CatalogCount > 0 {
		fmt.Fprintf(os.Stderr, "  catalog: %s (%s)\n", strings.Join(project.CatalogRoots, string(os.PathListSeparator)), catalogCountText(project.CatalogCount))
	}

	tool, ok := s.Tools[opts.toolName]
	if !ok {
		// A mistyped name is a usage error, not an unsatisfied tool: exit 1
		// is reserved for a declared tool whose desired state cannot be
		// verified. Nothing below this point observes the host.
		names := make([]string, 0, len(s.Tools))
		for name := range s.Tools {
			names = append(names, name)
		}
		sort.Strings(names)
		message := fmt.Sprintf("tool %q is not declared in the schema", opts.toolName)
		if len(names) > 0 {
			message += "; available tools: " + strings.Join(names, ", ")
		}
		if useJSON {
			out := jsonOutput{Errors: []validate.ValidationError{{
				Code:    validate.ErrToolNotFound,
				Field:   "tool",
				Message: message,
			}}}
			if encErr := writeMachineOutput(os.Stdout, "check", out); encErr != nil {
				fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", encErr)
				return exitWithCode(3)
			}
			return exitWithCode(2)
		}
		fmt.Fprintf(os.Stderr, "error: %s\n", message)
		return exitWithCode(2)
	}

	ex := newProjectExecutor(s, clan, facts, run.OSExecRunner{})
	checked, checkErr := ex.CheckDesiredState(ctx, tool, clan, *opts.live)
	if checkErr != nil {
		checked.Verification = plan.VerificationResult{State: plan.StateBroken, Detail: checkErr.Error()}
	}
	if useJSON {
		_ = writeMachineOutput(os.Stdout, "check", checkOutput{Tool: opts.toolName, Method: checked.Method, Status: checked.Verification.State, Verification: checked.Verification})
	} else if checked.Verification.State == plan.StateSatisfied {
		newCLIStyle(os.Stderr).ok("%s satisfies desired state (via %s)", opts.toolName, checked.Method)
	} else {
		newCLIStyle(os.Stderr).fail("%s desired state is %s: %s", opts.toolName, checked.Verification.State, checked.Verification.Detail)
	}
	if checkErr == nil && checked.Verification.State == plan.StateSatisfied {
		return nil
	}
	return exitWithCode(1)
}
