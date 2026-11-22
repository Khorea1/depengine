package app

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/spf13/cobra"
)

// catalogAquaUpdate is a read-only report for one Aqua-backed method. A version
// difference is informational: there is no implicit recipe rewrite or upgrade.
type catalogAquaUpdate struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Package string `json:"package"`
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	Status  string `json:"status"` // current, different, unknown
	Error   string `json:"error,omitempty"`
}

func newCatalogCheckUpdatesCmd() *cobra.Command {
	var roots []string
	var noCatalog, jsonOutput bool
	format := "text"
	cmd := &cobra.Command{
		Use:   "check-updates",
		Short: ifPT("Verificar versões de recipes Aqua", "Check versions of Aqua-backed recipes"),
		Long: ifPT(
			"Verifica somente recipes com backend Aqua explícito, consultando mise latest. Não modifica recipes nem instala ferramentas; falhas de consulta são reportadas, não tratadas como versões ausentes.",
			"Check only recipes explicitly using the Aqua backend through mise latest. Never modify recipes or install tools; failed queries are reported, not interpreted as missing versions.",
		),
		Example: `  depengine catalog check-updates --catalog "$(pwd)/recipes"
  depengine catalog check-updates --catalog "$(pwd)/recipes" --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := normalizeOutputFormat(&format, &jsonOutput); err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			cat, err := catalogFromCommand(cmd)
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			rows, failed, err := checkCatalogAquaUpdates(cmd.Context(), cat, run.OSExecRunner{})
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			if format == "json" {
				if err := writeMachineOutput(cmd.OutOrStdout(), "catalog-check-updates", rows); err != nil {
					return err
				}
			} else {
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
				if _, err := fmt.Fprintln(w, "NAME\tPACKAGE\tCURRENT\tLATEST\tSTATUS\tDETAIL"); err != nil {
					return err
				}
				for _, row := range rows {
					if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", row.Name, row.Package, row.Current, row.Latest, row.Status, row.Error); err != nil {
						return err
					}
				}
				if err := w.Flush(); err != nil {
					return err
				}
			}
			if failed > 0 {
				writef(cmd.ErrOrStderr(), "error: %d Aqua version queries could not be verified\n", failed)
				return exitWithCode(2)
			}
			return nil
		},
	}
	addCatalogFlags(cmd, &roots, &noCatalog)
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "shorthand for --format=json")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	return cmd
}

func checkCatalogAquaUpdates(ctx context.Context, catalog *config.Catalog, rn run.Runner) ([]catalogAquaUpdate, int, error) {
	entries, err := catalog.List()
	if err != nil {
		return nil, 0, err
	}
	rows := []catalogAquaUpdate{}
	failed := 0
	// The same Aqua package can be declared in multiple recipes. Reuse the
	// lookup result so the command is predictable and friendly to rate limits.
	cache := make(map[string]struct {
		version string
		err     error
	})
	for _, entry := range entries {
		recipe, err := catalog.Lookup(entry.Name)
		if err != nil {
			return nil, 0, err
		}
		for _, mc := range recipe.Schema.Tools[entry.Name].Methods {
			if mc.Kind != "asdf" || mc.Config["backend"] != "aqua" {
				continue
			}
			pkg, _ := mc.Config["pkg"].(string)
			current, _ := mc.Config["version"].(string)
			ref := "aqua:" + pkg
			row := catalogAquaUpdate{Name: entry.Name, Source: entry.Path, Package: ref, Current: current, Status: "unknown"}
			if _, err := parseAquaSource(ref); err != nil || !isConcreteAquaVersion(current) {
				row.Error = "Aqua package and concrete declared version are required"
			} else {
				result, ok := cache[ref]
				if !ok {
					result.version, result.err = aquaLatestVersion(ctx, rn, ref)
					cache[ref] = result
				}
				if result.err != nil {
					row.Error = result.err.Error()
				} else {
					row.Latest = result.version
					row.Status = "current"
					if current != result.version {
						row.Status = "different"
					}
				}
			}
			if row.Status == "unknown" {
				failed++
			}
			rows = append(rows, row)
		}
	}
	return rows, failed, nil
}
