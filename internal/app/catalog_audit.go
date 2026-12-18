package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/spf13/cobra"
)

// catalogAuditEntry is an independently checked filesystem recipe. Unlike
// Catalog.List, audit also examines recipes shadowed by higher-priority roots.
// A successful audit is a static policy check, not an origin or release check.
type catalogAuditEntry struct {
	Name       string            `json:"name"`
	Source     string            `json:"source"`
	RootIndex  int               `json:"root_index"`
	Status     string            `json:"status"` // valid or invalid, independent of whether this file is shadowed.
	ShadowedBy string            `json:"shadowed_by,omitempty"`
	Digest     string            `json:"digest,omitempty"`
	Candidates []importCandidate `json:"candidates"`
	Warnings   []string          `json:"warnings"`
	Errors     []string          `json:"errors"`
}

type catalogAuditReport struct {
	Roots   []string            `json:"roots"`
	Recipes []catalogAuditEntry `json:"recipes"`
	Checked int                 `json:"checked"`
	Failed  int                 `json:"failed"`
}

func newCatalogAuditCmd() *cobra.Command {
	var roots []string
	var noCatalog, jsonOutput bool
	format := "text"
	cmd := &cobra.Command{
		Use:   "audit",
		Short: ifPT("Auditar receitas locais, inclusive as sobrepostas", "Audit local recipes, including shadowed entries"),
		Long: ifPT(
			"Valida estaticamente todas as receitas TOML das raízes de catálogo, incluindo as sobrepostas. Não executa candidatos, consulta fontes remotas nem verifica a identidade do publicador. Receitas embutidas são verificadas nos testes do projeto.",
			"Statically validate every TOML recipe in catalog roots, including shadowed entries. Never execute candidates, contact remote sources or authenticate publishers. Embedded recipes are checked by the project's tests.",
		),
		Example: `  depengine catalog audit --catalog "$(pwd)/recipes"
  depengine catalog audit --catalog "$(pwd)/recipes" --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := normalizeOutputFormat(&format, &jsonOutput); err != nil {
				writef(cmd.ErrOrStderr(), "error: %v\n", err)
				return exitWithCode(2)
			}
			cat, err := catalogFromCommand(cmd)
			if err != nil {
				return catalogAuditFailure(cmd, format, err)
			}
			// An absent platform-default root is legal. Explicit CLI/environment
			// roots were already checked by ResolveCatalogRoots and must stay
			// readable during the audit.
			allowMissing := !cmd.Flags().Changed("catalog") && os.Getenv(config.CatalogEnv) == ""
			report, err := auditCatalogRoots(cat.Roots(), allowMissing)
			if err != nil {
				return catalogAuditFailure(cmd, format, err)
			}
			if format == "json" {
				if err := writeMachineOutput(cmd.OutOrStdout(), "catalog-audit", report); err != nil {
					return err
				}
			} else if err := writeCatalogAuditText(cmd.OutOrStdout(), report); err != nil {
				return err
			}
			if report.Failed > 0 {
				writef(cmd.ErrOrStderr(), "error: %d of %d catalog recipes failed audit\n", report.Failed, report.Checked)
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

func catalogAuditFailure(cmd *cobra.Command, format string, err error) error {
	writef(cmd.ErrOrStderr(), "error: %v\n", err)
	if format == "json" {
		if writeErr := writeMachineOutput(cmd.OutOrStdout(), "catalog-audit", map[string]string{"error": err.Error()}); writeErr != nil {
			return writeErr
		}
	}
	return exitWithCode(2)
}

// auditCatalogRoots independently validates every on-disk TOML/Lua recipe. It does not
// use Lookup (which would hide shadowed files), contact the network or mutate
// catalog files. Errors within a recipe do not suppress other findings.
func auditCatalogRoots(roots []string, allowMissing bool) (*catalogAuditReport, error) {
	report := &catalogAuditReport{
		Roots: append([]string{}, roots...), Recipes: []catalogAuditEntry{},
	}
	seen := make(map[string]string)
	caseFolded := make(map[string]string)
	for index, root := range roots {
		entries, err := os.ReadDir(root)
		if os.IsNotExist(err) && allowMissing {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("catalog root %s: list: %w", root, err)
		}
		// Lookup prefers TOML over Lua in the same root, but ReadDir
		// sorts x.lua before x.toml. Precompute those local winners.
		for _, dirent := range entries {
			if name, ok := strings.CutSuffix(dirent.Name(), ".toml"); ok && seen[name] == "" {
				seen[name] = filepath.Join(root, dirent.Name())
			}
		}
		for _, dirent := range entries {
			filename := dirent.Name()
			ext := filepath.Ext(filename)
			if ext != ".toml" && ext != ".lua" {
				continue
			}
			name := strings.TrimSuffix(filename, ext)
			file := filepath.Join(root, filename)
			entry := catalogAuditEntry{
				Name: name, Source: file, RootIndex: index,
				Candidates: []importCandidate{}, Warnings: []string{}, Errors: []string{},
			}
			if winner, exists := seen[name]; exists && winner != file {
				entry.ShadowedBy = winner
			} else {
				seen[name] = file
			}
			if winner, exists := caseFolded[strings.ToLower(name)]; exists && winner != name {
				entry.Errors = append(entry.Errors, fmt.Sprintf("name %q conflicts case-insensitively with %q (not portable across catalog filesystems)", name, winner))
			} else {
				caseFolded[strings.ToLower(name)] = name
			}
			if err := config.ValidateCatalogName(name); err != nil {
				entry.Errors = append(entry.Errors, err.Error())
			}
			info, err := dirent.Info() // Lstat: never follow a symlink while deciding whether to audit it.
			if err != nil {
				entry.Errors = append(entry.Errors, fmt.Sprintf("inspect file: %v", err))
			} else if !info.Mode().IsRegular() {
				entry.Errors = append(entry.Errors, "recipe must be a regular file, not a symlink or directory")
			} else {
				auditRecipeFile(&entry)
			}
			entry.Status = "valid"
			if len(entry.Errors) > 0 {
				entry.Status = "invalid"
				report.Failed++
			}
			report.Recipes = append(report.Recipes, entry)
			report.Checked++
		}
	}
	return report, nil
}

func auditRecipeFile(entry *catalogAuditEntry) {
	raw, err := config.ReadDeclaration(entry.Source)
	if err != nil {
		entry.Errors = append(entry.Errors, fmt.Sprintf("read recipe: %v", err))
		return
	}
	schema, err := config.ParseRecipeBytes(entry.Source, raw, nil)
	if err != nil {
		entry.Errors = append(entry.Errors, err.Error())
		return
	}
	declaredName, tool := singleRecipeTool(schema)
	if tool == nil || declaredName != entry.Name {
		entry.Errors = append(entry.Errors, fmt.Sprintf("filename %q does not match declared recipe %q", entry.Name, declaredName))
		return
	}
	warnings, err := config.Validate(schema, exec.RegisteredKinds())
	if err != nil {
		entry.Errors = append(entry.Errors, err.Error())
	}
	for _, warning := range warnings {
		entry.Warnings = append(entry.Warnings, strings.TrimPrefix(warning, "warning: "))
	}
	if err := validateCatalogRecipe(schema); err != nil {
		entry.Errors = append(entry.Errors, err.Error())
	}
	preview, err := inspectImportRecipe(entry.Source, entry.Name, tool, raw)
	if err != nil {
		entry.Errors = append(entry.Errors, err.Error())
		return
	}
	entry.Digest = preview.Digest
	entry.Candidates = append(entry.Candidates, preview.Candidates...)
	entry.Warnings = append(entry.Warnings, preview.Warnings...)
	entry.Errors = append(entry.Errors, preview.Errors...)
}

func writeCatalogAuditText(out io.Writer, report *catalogAuditReport) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "STATUS\tNAME\tSOURCE"); err != nil {
		return err
	}
	for _, entry := range report.Recipes {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", entry.Status, entry.Name, entry.Source); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for _, entry := range report.Recipes {
		for _, problem := range entry.Errors {
			if _, err := fmt.Fprintf(out, "  %s: %s\n", entry.Source, problem); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(out, "Audited %d recipes: %d valid, %d invalid (static only; publisher and remote artifacts are not verified).\n", report.Checked, report.Checked-report.Failed, report.Failed)
	return err
}
