package app

import (
	"fmt"

	"github.com/Khorea1/depengine/internal/bundle"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/validate"
	"github.com/spf13/cobra"
)

// errRuntime is the machine-readable class for lock and transfer failures that
// are not schema findings. It matches the code `audit` already emits.
const errRuntime validate.ErrorCode = "E_RUNTIME"

func newBundleCmd() *cobra.Command {
	root := &cobra.Command{
		Use:     "bundle",
		Short:   ifPT("Exportar artefatos fixados para uso offline", "Manage offline artifact bundles"),
		Example: `  depengine bundle export --output ./offline-bundle`,
		GroupID: groupExport,
		RunE:    func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	root.AddCommand(newBundleExportCmd())
	return root
}

func newBundleExportCmd() *cobra.Command {
	lockPath := new(string)
	output := new(string)
	exportJSON := new(bool)
	exportFormat := new(string)
	cmd := &cobra.Command{
		Use:     "export",
		Short:   ifPT("Exportar artefatos do lock v2", "Export artifacts from a v2 lockfile"),
		Example: `  depengine bundle export --lock depengine.lock --output ./offline-bundle`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			stdout := cmd.OutOrStdout()
			stderr := cmd.ErrOrStderr()
			if err := normalizeOutputFormat(exportFormat, exportJSON); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			useJSON := *exportFormat == "json"
			fail := func(code validate.ErrorCode, field, message string, exit int) error {
				if useJSON {
					out := jsonOutput{Errors: []validate.ValidationError{{Code: code, Field: field, Message: message}}}
					if encErr := writeMachineOutput(stdout, "bundle export", out); encErr != nil {
						_, _ = fmt.Fprintf(stderr, "error encoding JSON: %v\n", encErr)
						return exitWithCode(3)
					}
					return exitWithCode(exit)
				}
				_, _ = fmt.Fprintf(stderr, "error: %s\n", message)
				return exitWithCode(exit)
			}
			// Validate usage before reading the lock so a missing flag never
			// depends on an unrelated file being present.
			if *output == "" {
				return fail(validate.ErrRequiredField, "output",
					"--output is required. Example: depengine bundle export --output ./offline-bundle", 2)
			}
			path := *lockPath
			if path == "" {
				path = "depengine.lock"
			}
			lk, err := lock.Load(path)
			if err != nil {
				return fail(errRuntime, "lock", fmt.Sprintf("load lockfile %s: %v", path, err), 3)
			}
			if lk == nil || lk.Version != lock.CurrentVersion {
				return fail(errRuntime, "lock", "bundle export requires a readable v2 lockfile", 3)
			}
			doc, err := lk.ProjectionDocument()
			if err != nil {
				return fail(errRuntime, "lock", err.Error(), 3)
			}
			if err := bundle.ExportContext(cmd.Context(), *output, doc); err != nil {
				return fail(errRuntime, "artifact", err.Error(), 3)
			}
			if useJSON {
				payload := bundleExportMachineReport{LockPath: path, Output: *output, Artifacts: len(doc.Entries)}
				if err := writeMachineOutput(stdout, "bundle export", payload); err != nil {
					return exitWithCode(3)
				}
				return nil
			}
			if _, err := fmt.Fprintf(stdout, "Bundle exported to %s\n", *output); err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(lockPath, "lock", "", "v2 lockfile to read (default depengine.lock)")
	cmd.Flags().StringVarP(output, "output", "o", "", "new bundle directory to create (required)")
	cmd.Flags().BoolVar(exportJSON, "json", false, "shorthand for --format=json")
	cmd.Flags().StringVar(exportFormat, "format", "text", "output format: text or json")
	return cmd
}

// bundleExportMachineReport is the `bundle export --format json` payload.
type bundleExportMachineReport struct {
	LockPath  string `json:"lock_path"`
	Output    string `json:"output"`
	Artifacts int    `json:"artifacts"`
}
