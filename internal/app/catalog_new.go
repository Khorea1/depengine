package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
)

// A narrow identifier grammar is intentional: this is an Aqua registry package
// reference, not a URL, shell fragment, or a general mise backend spec. Broader
// registry syntax needs a separately reviewed contract, not interpolation.
// Aqua can name a specific binary in a multi-tool repository (e.g. kubectl).
var aquaPackageID = regexp.MustCompile(`^aqua:([A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*){1,2})$`)
var aquaConcreteVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,127}$`)

func newCatalogNewCmd() *cobra.Command {
	var sources []string
	var version, output, description string
	var latest bool
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: ifPT("Gerar uma receita revisável", "Scaffold a reviewable recipe"),
		Long: ifPT(
			"Gera uma receita declarativa a partir de identificadores método:pacote informados pelo operador ou de uma entrada Aqua. Sem --output, imprime TOML para revisão. --latest é exclusivo do Aqua. Não instala ferramentas nem verifica a disponibilidade dos pacotes.",
			"Scaffold a declarative recipe from operator-supplied method:package identifiers or an Aqua entry. Without --output, print TOML for review. --latest is Aqua-only. Never install tools or verify package availability.",
		),
		Example: `  depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --version 14.1.1
  depengine catalog new ripgrep --from aqua:BurntSushi/ripgrep --latest --output recipes/ripgrep.toml
  depengine catalog new fd --from pacman:fd --from apt:fd-find --from cargo:fd-find`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateCatalogName(args[0]); err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			if output != "" && filepath.Base(output) != args[0]+".toml" {
				return catalogNewFailure(cmd, fmt.Sprintf("output must end in %s.toml for catalog lookup", args[0]))
			}
			var raw []byte
			var err error
			if len(sources) == 1 && strings.HasPrefix(sources[0], "aqua:") {
				if (version == "") == !latest {
					return catalogNewFailure(cmd, "specify exactly one of --version or --latest for Aqua")
				}
				if latest {
					version, err = aquaLatestVersion(cmd.Context(), run.OSExecRunner{}, sources[0])
					if err != nil {
						return catalogNewFailure(cmd, err.Error())
					}
				}
				raw, err = scaffoldAquaRecipe(args[0], sources[0], version, description)
			} else {
				if version != "" || latest {
					return catalogNewFailure(cmd, "--version and --latest require a single Aqua source")
				}
				raw, err = scaffoldPackageRecipe(args[0], sources, description)
			}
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
	cmd.Flags().StringArrayVar(&sources, "from", nil, "method:package (repeatable), or aqua:owner/repo[/tool]")
	cmd.Flags().StringVar(&description, "description", "", "literal tool description")
	cmd.Flags().StringVar(&version, "version", "", "exact Aqua publisher version to record in the recipe")
	cmd.Flags().BoolVar(&latest, "latest", false, "query mise latest and record the resulting concrete Aqua version")
	cmd.Flags().StringVar(&output, "output", "", "new <name>.toml path; never overwrite an existing file")
	_ = cmd.MarkFlagRequired("from")
	return cmd
}

func catalogNewFailure(cmd *cobra.Command, message string) error {
	writef(cmd.ErrOrStderr(), "error: %s\n", message)
	return exitWithCode(2)
}

func scaffoldAquaRecipe(name, source, version, description string) ([]byte, error) {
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
	header, err := scaffoldRecipeHeader(name, description, []string{"asdf"})
	if err != nil {
		return nil, err
	}
	raw := []byte(header + fmt.Sprintf(`
[packages.%q.asdf]
pkg = %q
backend = "aqua"
version = %q
`, name, pkg, version))
	return validateScaffoldRecipe(name, raw)
}

// Package sources deliberately accept only simple identifiers, not flags,
// URLs, placeholders or shell fragments. Complex recipes remain hand-authored.
var scaffoldPackageID = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9._+@/-]*$`)

func scaffoldPackageRecipe(name string, sources []string, description string) ([]byte, error) {
	if err := config.ValidateCatalogName(name); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("at least one --from method:package is required")
	}
	var methods strings.Builder
	var selectors []string
	seen := make(map[string]bool)
	for _, source := range sources {
		kind, pkg, ok := strings.Cut(source, ":")
		contract, known := methodkind.Lookup(kind)
		if !ok || !known || !contract.AllowString || contract.Fields["pkg"].Type != methodkind.String || !scaffoldPackageID.MatchString(pkg) || strings.Contains(pkg, "//") || strings.Contains(pkg, "/../") || strings.HasSuffix(pkg, "/..") {
			return nil, fmt.Errorf("invalid --from %q: expected a supported simple method:package identifier", source)
		}
		if seen[kind] {
			return nil, fmt.Errorf("duplicate method %q; edit the recipe for multiple variants", kind)
		}
		seen[kind] = true
		label := kind
		if kind != "native" && methodkind.IsNativeKind(kind) {
			clans := scaffoldNativeClans(kind)
			if len(clans) == 0 {
				return nil, fmt.Errorf("cannot determine the host clan for %q; declare this method manually", kind)
			}
			// A label prevents native-manager selectors from being rewritten
			// to the generic native method. The condition prevents trying a
			// distro's package manager on a different host.
			label = "via-" + kind
			fmt.Fprintf(&methods, "\n[packages.%q.%q]\nkind = %q\npkg = %q\nwhen = { distro_family = [%s] }\n", name, label, kind, pkg, quoteScaffoldStrings(clans))
		} else {
			fmt.Fprintf(&methods, "\n[packages.%q.%q]\npkg = %q\n", name, label, pkg)
		}
		selectors = append(selectors, label)
	}
	header, err := scaffoldRecipeHeader(name, description, selectors)
	if err != nil {
		return nil, err
	}
	return validateScaffoldRecipe(name, []byte(header+methods.String()))
}

// Derive the host gate from the existing native registry. If the condition
// would also match a clan with a different provider (e.g. OpenWrt's historical
// family alias), refuse to guess and leave the recipe to the operator.
func scaffoldNativeClans(kind string) []string {
	var clans []string
	alias, hasAlias := native.ManagerNameToClan(kind)
	for _, clan := range native.KnownClans() {
		if slices.Contains(native.ManagerNamesForClan(clan), kind) || hasAlias && clan == alias {
			clans = append(clans, clan)
		}
	}
	for _, clan := range native.KnownClans() {
		if platform.MatchesDistroFamily(clan, clans) && !slices.Contains(clans, clan) {
			return nil
		}
	}
	return clans
}

func quoteScaffoldStrings(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return strings.Join(quoted, ", ")
}

func scaffoldRecipeHeader(name, description string, selectors []string) (string, error) {
	var header strings.Builder
	fmt.Fprintf(&header, "recipe_version = 1\n\n[packages.%q]\n", name)
	fmt.Fprintf(&header, "method_only = [%s]\n", quoteScaffoldStrings(selectors))
	if description != "" {
		metadata, err := toml.Marshal(map[string]string{"description": description})
		if err != nil {
			return "", err
		}
		header.Write(metadata)
	}
	return header.String(), nil
}

func validateScaffoldRecipe(name string, raw []byte) ([]byte, error) {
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
	if matches == nil {
		return "", fmt.Errorf("invalid --from %q: expected aqua:owner/repo[/tool]", source)
	}
	return matches[1], nil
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
