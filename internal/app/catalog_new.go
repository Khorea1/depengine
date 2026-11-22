package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/spf13/cobra"
)

// A narrow identifier grammar is intentional: this is an Aqua registry package
// reference, not a URL, shell fragment, or a general mise backend spec. Broader
// registry syntax needs a separately reviewed contract, not interpolation.
var aquaPackageID = regexp.MustCompile(`^aqua:([A-Za-z0-9][A-Za-z0-9._-]*)/([A-Za-z0-9][A-Za-z0-9._-]*)$`)
var aquaConcreteVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,127}$`)

func newCatalogNewCmd() *cobra.Command {
	var source, version, output string
	var latest bool
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: ifPT("Gerar uma recipe revisável a partir do Aqua", "Scaffold a reviewable recipe backed by Aqua"),
		Long: ifPT(
			"Gera uma receita declarativa para o backend Aqua do mise. Sem --output, imprime TOML para revisão. --latest consulta somente a versão via mise e a fixa na receita; nunca instala ferramentas nem altera a configuração global do mise.",
			"Scaffold a declarative recipe for mise's Aqua backend. Without --output, print TOML for review. --latest queries the version through mise and pins it in the recipe; never installs tools or changes global mise configuration.",
		),
		Example: `  depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --version 14.1.1
  depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --latest --output recipes/ripgrep.toml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateCatalogName(args[0]); err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			if _, err := parseAquaSource(source); err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			if output != "" && filepath.Base(output) != args[0]+".toml" {
				return catalogNewFailure(cmd, fmt.Sprintf("output must end in %s.toml for catalog lookup", args[0]))
			}
			if (version == "") == !latest {
				return catalogNewFailure(cmd, "specify exactly one of --version or --latest")
			}
			if latest {
				var err error
				version, err = aquaLatestVersion(cmd.Context(), run.OSExecRunner{}, source)
				if err != nil {
					return catalogNewFailure(cmd, err.Error())
				}
			}
			raw, err := scaffoldAquaRecipe(args[0], source, version)
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			if output == "" {
				_, err = cmd.OutOrStdout().Write(raw)
				return err
			}
			if err := writeNewCatalogRecipe(output, args[0], raw); err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", output)
			return err
		},
	}
	cmd.Flags().StringVar(&source, "from", "", "Aqua registry package: aqua:owner/repo")
	cmd.Flags().StringVar(&version, "version", "", "exact publisher version to record in the recipe")
	cmd.Flags().BoolVar(&latest, "latest", false, "query mise latest and record the resulting concrete version")
	cmd.Flags().StringVar(&output, "output", "", "new <name>.toml path; never overwrite an existing file")
	_ = cmd.MarkFlagRequired("from")
	return cmd
}

func catalogNewFailure(cmd *cobra.Command, message string) error {
	writef(cmd.ErrOrStderr(), "error: %s\n", message)
	return exitWithCode(2)
}

func scaffoldAquaRecipe(name, source, version string) ([]byte, error) {
	if err := config.ValidateCatalogName(name); err != nil {
		return nil, err
	}
	pkg, err := parseAquaSource(source)
	if err != nil {
		return nil, err
	}
	if !isConcreteAquaVersion(version) {
		return nil, fmt.Errorf("invalid version %q: use a concrete publisher version or --latest", version)
	}
	// Inputs are grammar-constrained before interpolation. No hooks, templates,
	// custom commands or opaque unverified artifact URLs are generated.
	raw := []byte(fmt.Sprintf(`recipe_version = 1

[packages.%s]
method_only = ["asdf"]

[packages.%s.asdf]
pkg = %q
backend = "aqua"
version = %q
`, name, name, pkg, version))
	schema, err := config.ParseRecipeBytes(name+".toml", raw, nil)
	if err != nil {
		return nil, fmt.Errorf("generated recipe: %w", err)
	}
	if _, err := config.Validate(schema, exec.RegisteredKinds()); err != nil {
		return nil, fmt.Errorf("generated recipe: %w", err)
	}
	if err := validateCatalogRecipe(schema); err != nil {
		return nil, fmt.Errorf("generated recipe: %w", err)
	}
	return raw, nil
}

// parseAquaSource is the single admission check for untrusted registry names,
// both before subprocess lookup and before writing TOML.
func parseAquaSource(source string) (string, error) {
	matches := aquaPackageID.FindStringSubmatch(source)
	if matches == nil || matches[1] == "." || matches[1] == ".." || matches[2] == "." || matches[2] == ".." {
		return "", fmt.Errorf("invalid --from %q: expected aqua:owner/repo", source)
	}
	return matches[1] + "/" + matches[2], nil
}

func isConcreteAquaVersion(version string) bool {
	if !aquaConcreteVersion.MatchString(version) {
		return false
	}
	switch strings.ToLower(version) {
	case "latest", "stable", "lts", "system", "nightly", "next", "canary", "edge", "preview":
		return false
	}
	return true
}

// aquaLatestVersion relies on mise's Aqua registry reader instead of copying
// and maintaining a second Aqua YAML parser. Only the version is queried; the
// registry and any checksum verification remain the mise backend's concern.
func aquaLatestVersion(ctx context.Context, rn run.Runner, source string) (string, error) {
	if _, err := parseAquaSource(source); err != nil {
		return "", err
	}
	result := rn.Run(ctx, "mise", "latest", source)
	if err := run.CheckResultCompleteOutput(result, "mise: latest"); err != nil {
		return "", fmt.Errorf("resolve %s: %w", source, err)
	}
	version := strings.TrimSpace(string(result.Stdout))
	if !isConcreteAquaVersion(version) {
		return "", fmt.Errorf("mise returned an invalid or non-concrete version for %s", source)
	}
	return version, nil
}

func writeNewCatalogRecipe(output, name string, raw []byte) error {
	if filepath.Base(output) != name+".toml" {
		return fmt.Errorf("output must end in %s.toml for catalog lookup", name)
	}
	// O_EXCL prevents overwriting existing files or following an existing
	// symlink. The destination's parent must already exist.
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- operator-supplied output path.
	if err != nil {
		return fmt.Errorf("create recipe: %w", err)
	}
	if _, err = file.Write(raw); err != nil {
		_ = file.Close()
		_ = os.Remove(output)
		return fmt.Errorf("write recipe: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(output)
		return fmt.Errorf("close recipe: %w", err)
	}
	return nil
}
