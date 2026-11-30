package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/spf13/cobra"
)

type optionalSelectionKey struct{}

func addOptionalFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.String("with-optional", "", "enable all optional requirements, or only a comma-separated list (=name,name)")
	flags.Lookup("with-optional").NoOptDefVal = "*"
	flags.Bool("without-optional", false, "disable all optional requirements, overriding the manifest")
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		with, err := flags.GetString("with-optional")
		if err != nil {
			return err
		}
		without, err := flags.GetBool("without-optional")
		if err != nil {
			return err
		}
		if flags.Changed("with-optional") && flags.Changed("without-optional") {
			return &UsageError{err: fmt.Errorf("--with-optional and --without-optional are mutually exclusive"), usage: usageText(cmd)}
		}
		var names []string
		switch {
		case flags.Changed("with-optional"):
			names = strings.Split(with, ",")
			for i := range names {
				names[i] = strings.TrimSpace(names[i])
			}
		case without:
			// Explicit empty selection overrides inherited preferences.
		default:
			return nil
		}
		selection, err := config.ParseOptionalSelection(names)
		if err != nil {
			return &UsageError{err: err, usage: usageText(cmd)}
		}
		cmd.SetContext(context.WithValue(cmd.Context(), optionalSelectionKey{}, &selection))
		return nil
	}
}

// hasSelectedOptionalDependencies distinguishes enabled extra edges from tools
// that are mandatory regardless of the optional selection.
func hasSelectedOptionalDependencies(tools map[string]*config.Tool) bool {
	for _, tool := range tools {
		if len(tool.GraphDependencies()) > len(tool.Requires) {
			return true
		}
	}
	return false
}

func optionalSelectionFromContext(ctx context.Context) *config.OptionalSelection {
	if ctx == nil {
		return nil
	}
	selection, _ := ctx.Value(optionalSelectionKey{}).(*config.OptionalSelection)
	return selection
}
