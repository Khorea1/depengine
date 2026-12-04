package app

import (
	"fmt"
	"text/tabwriter"

	"github.com/Khorea1/depengine/internal/run"
	"github.com/spf13/cobra"
)

// newCatalogCmd exposes explicit catalog discovery without loading a project,
// probing the host, or changing the normal lookup-only resolution path.
func newCatalogCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "catalog",
		Short:   ifPT("Explorar receitas do catálogo", "Explore catalog recipes"),
		GroupID: groupInspect,
	}
	var roots []string
	var noCatalog, jsonOutput bool
	format := "text"
	list := &cobra.Command{
		Use:   "list",
		Short: ifPT("Listar receitas efetivas e suas origens", "List effective recipes and their sources"),
		Long: ifPT(
			"Lista as receitas alcançáveis nas raízes configuradas, com a primeira ocorrência de cada nome prevalecendo. Valida as receitas sem consultar o host ou alterar arquivos.",
			"List reachable recipes in configured roots, with the first occurrence of each name winning. Validate recipes without probing the host or changing files.",
		),
		Example: `  depengine catalog list
  depengine catalog list --catalog "$(pwd)/recipes"
  depengine catalog list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := normalizeOutputFormat(&format, &jsonOutput); err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "error: %v\n", err)
				return exitWithCode(2)
			}
			cat, err := catalogFromCommand(cmd)
			if err != nil {
				return catalogListFailure(cmd, format, err)
			}
			entries, err := cat.List()
			if err != nil {
				return catalogListFailure(cmd, format, err)
			}
			for i := range entries {
				entries[i].Description = run.RedactSensitiveText(entries[i].Description)
			}
			if format == "json" {
				return writeMachineOutput(cmd.OutOrStdout(), "catalog-list", entries)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(w, "NAME\tSOURCE\tDESCRIPTION"); err != nil {
				return err
			}
			for _, entry := range entries {
				if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", entry.Name, entry.Path, entry.Description); err != nil {
					return err
				}
			}
			return w.Flush()
		},
	}
	addCatalogFlags(list, &roots, &noCatalog)
	list.Flags().BoolVar(&jsonOutput, "json", false, "shorthand for --format=json")
	list.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.AddCommand(list, newCatalogAuditCmd(), newCatalogNewCmd(), newCatalogCheckUpdatesCmd(), newCatalogAquaPreviewCmd())
	return cmd
}

// catalogListFailure preserves a single machine envelope for --json failures
// and reports catalog configuration/recipe errors as usage errors (exit 2).
func catalogListFailure(cmd *cobra.Command, format string, err error) error {
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "error: %v\n", err)
	if format == "json" {
		if writeErr := writeMachineOutput(cmd.OutOrStdout(), "catalog-list", map[string]string{"error": err.Error()}); writeErr != nil {
			return writeErr
		}
	}
	return exitWithCode(2)
}
