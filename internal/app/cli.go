package app

import (
	"fmt"
	"strings"

	"github.com/Khorea1/depengine/internal/i18n"
	"github.com/spf13/cobra"
)

// Command groups, in the order they should render in `depengine help`.
// These replace the hand-rolled bilingual tables in the old usage.go: Cobra
// renders one aligned, grouped listing straight from each command's Short
// text, instead of a second copy of every command name/description that had
// to be kept in sync by hand.
const (
	groupManage  = "manage"
	groupInspect = "inspect"
	groupExport  = "export"
)

var Version = "dev"

// ifPT picks the PT-BR or EN variant of a short UI label — used only for
// command Short/Long text. Localization is opt-in via DEPENGINE_LANG (see
// docs/compatibility.md); locale variables are not consulted.
func ifPT(pt, en string) string {
	if i18n.GetLocale() == "en" {
		return en
	}
	return pt
}

// newRootCmd builds the full depengine command tree. Every flag a command
// accepts is declared exactly once, right where the command itself is
// constructed — Cobra derives --help, error messages, and shell completion
// from that single declaration instead of the three hand-maintained copies
// (main.go's switch, help.go's printCommandHelp, and the bash/zsh/fish
// completion scripts) this replaces.
func newRootCmd() *cobra.Command {
	short := ifPT(
		"Motor distro-agnóstico de instalação de dependências",
		"Distro-agnostic dependency installer",
	)

	var showVersion bool
	root := &cobra.Command{
		Use:           "depengine",
		Short:         short,
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return prepareAutoSchemaSelection(cmd)
		},
		// Command handlers return typed exit errors after deferred cleanup;
		// only main translates those errors into process exit codes.
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				printVersion()
				return nil
			}
			return cmd.Help()
		},
	}
	// `-v`/`--version` on the root command, in addition to the `version`
	// subcommand below — both existed before and both still work.
	root.Flags().BoolVarP(&showVersion, "version", "v", false, ifPT("Mostrar versão", "Show version"))

	root.AddGroup(
		&cobra.Group{ID: groupManage, Title: ifPT("Gerenciar ferramentas:", "Manage tools:")},
		&cobra.Group{ID: groupInspect, Title: ifPT("Inspecionar:", "Inspect:")},
		&cobra.Group{ID: groupExport, Title: ifPT("Exportar e integrar:", "Export & integrate:")},
	)

	root.AddCommand(
		newInitCmd(),
		newAddCmd(),
		newMigratePreviewCmd(),
		newImportCmd(),
		newCatalogCmd(),
		newInstallCmd(),
		newUpgradeCmd(),
		newRemoveCmd(),
		newForgetCmd(),
		newUndoCmd(),
		newStatusCmd(),
		newCheckCmd(),
		newValidateCmd(),
		newWhyCmd(),
		newDoctorCmd(),
		newAuditCmd(),
		newExplainCmd(),
		newJournalCmd(),
		newTutorialCmd(),
		newGraphCmd(),
		newDiffCmd(),
		newUpdateCmd(),
		newSelfCmd(),
		newSBOMCmd(),
		newVersionCmd(),
		newBundleCmd(),
	)
	root.SetHelpCommand(newHelpCmd(root))
	wrapUsageValidation(root)

	return root
}

// prepareAutoSchemaSelection refreshes the pure auto-discovery result at
// invocation time and reports ambiguity exactly once. Commands whose --schema
// flag is optional/empty (status/remove/init) are not auto-discovery users,
// and an explicit --schema always wins silently.
func prepareAutoSchemaSelection(cmd *cobra.Command) error {
	flag := cmd.Flags().Lookup("schema")
	if flag == nil || flag.Changed {
		return nil
	}

	usesAutoDefault := false
	for _, candidate := range schemaCandidateNames {
		if flag.DefValue == candidate {
			usesAutoDefault = true
			break
		}
	}
	if !usesAutoDefault {
		return nil
	}

	discovery := discoverDefaultSchema()
	if err := flag.Value.Set(discovery.Selected); err != nil {
		return err
	}
	if len(discovery.Found) > 1 {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(),
			"warning: multiple schema files found (%s) — using %q. "+
				"This is ambiguous: pass --schema explicitly to silence this warning, "+
				"or remove the file(s) you don't intend to use.\n",
			strings.Join(discovery.Found, ", "), discovery.Selected); err != nil {
			return err
		}
	}
	return nil
}

func NewRootCmd() *cobra.Command { return newRootCmd() }

func printVersion() {
	fmt.Println("depengine " + Version)
	fmt.Println(ifPT(
		"Motor distro-agnóstico de instalação de dependências",
		"Distro-agnostic dependency installer",
	))
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "version",
		Short:  ifPT("Mostrar versão", "Show version"),
		Args:   cobra.NoArgs,
		Hidden: true, // discoverable via -v/--version; kept for backward compat
		Run: func(cmd *cobra.Command, args []string) {
			printVersion()
		},
	}
}

// newHelpCmd rebuilds cobra's default help command (find the target command
// by args, print its help) and adds --man, so `depengine help --man` keeps
// working exactly as before instead of moving to a new subcommand.
func newHelpCmd(root *cobra.Command) *cobra.Command {
	var man bool
	cmd := &cobra.Command{
		Use:   "help [command]",
		Short: ifPT("Ajuda sobre qualquer comando", "Help about any command"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if man {
				printManPage(cmd.Context())
				return nil
			}
			target, remaining, err := root.Find(args)
			if err != nil || target == nil || len(remaining) > 0 {
				nearest := root
				if target != nil {
					nearest = target
				}
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "error: unknown help topic %q\nNext: %s --help\n", strings.Join(args, " "), nearest.CommandPath())
				return exitWithCode(2)
			}
			target.InitDefaultHelpFlag()
			return target.Help()
		},
	}
	cmd.Flags().BoolVar(&man, "man", false, ifPT("Mostrar a man page", "Show the man page"))
	return cmd
}
