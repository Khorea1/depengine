package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type aquaOfflineDocument struct {
	Packages []aquaOfflinePackage `yaml:"packages"`
}

type aquaOfflinePackage struct {
	Type          string            `yaml:"type"`
	RepoOwner     string            `yaml:"repo_owner"`
	RepoName      string            `yaml:"repo_name"`
	Description   string            `yaml:"description"`
	Asset         string            `yaml:"asset"`
	SupportedEnvs []string          `yaml:"supported_envs"`
	Replacements  map[string]string `yaml:"replacements"`
	Files         []struct {
		Name string `yaml:"name"`
		Src  string `yaml:"src"`
	} `yaml:"files"`
	Checksum struct {
		Type       string `yaml:"type"`
		Asset      string `yaml:"asset"`
		FileFormat string `yaml:"file_format"`
		Algorithm  string `yaml:"algorithm"`
		Enabled    *bool  `yaml:"enabled"`
	} `yaml:"checksum"`
}

var aquaOfflineHash = regexp.MustCompile(`^[a-f0-9]{64}$`)
var aquaOfflineRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)
var aquaOfflinePart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

const aquaOfflineMaxBytes = 1 << 20

func validateAquaYAMLNode(node *yaml.Node, depth int) error {
	if depth > 32 || node.Anchor != "" || node.Kind == yaml.AliasNode || node.Style&yaml.TaggedStyle != 0 {
		return fmt.Errorf("yaml tags, anchors, aliases, and nesting beyond 32 levels are unsupported")
	}
	switch node.Kind {
	case yaml.DocumentNode:
	case yaml.MappingNode:
		if node.Tag != "!!map" {
			return fmt.Errorf("unsupported YAML mapping tag %q", node.Tag)
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
				return fmt.Errorf("YAML mapping keys must be strings")
			}
			if value.Kind == yaml.ScalarNode && value.Tag == "!!bool" && key.Value != "enabled" {
				return fmt.Errorf("unexpected boolean in %q", key.Value)
			}
		}
	case yaml.SequenceNode:
		if node.Tag != "!!seq" {
			return fmt.Errorf("unsupported YAML sequence tag %q", node.Tag)
		}
		for _, child := range node.Content {
			if child.Kind == yaml.ScalarNode && child.Tag != "!!str" {
				return fmt.Errorf("YAML list values must be strings")
			}
		}
	case yaml.ScalarNode:
		if node.Tag != "!!str" && node.Tag != "!!bool" {
			return fmt.Errorf("unsupported YAML scalar tag %q", node.Tag)
		}
	default:
		return fmt.Errorf("unsupported YAML node")
	}
	for _, child := range node.Content {
		if err := validateAquaYAMLNode(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func newCatalogAquaPreviewCmd() *cobra.Command {
	var input, sourceHash, revision, version, artifactHash string
	cmd := &cobra.Command{
		Use:   "aqua-preview <name>",
		Short: "Translate a restricted Aqua entry offline for review",
		Long:  "Read one local Aqua YAML entry, check its supplied SHA-256, and print a linux/amd64 recipe for review. The revision and artifact hash are operator assertions, not authenticated provenance. Unsupported metadata is rejected. No installation or catalog write occurs.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			file, err := os.Open(input) // #nosec G304 -- explicit operator-selected input
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			defer func() { _ = file.Close() }()
			raw, err := io.ReadAll(io.LimitReader(file, aquaOfflineMaxBytes+1))
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			result, err := translateAquaOffline(args[0], raw, sourceHash, revision, version, artifactHash)
			if err != nil {
				return catalogNewFailure(cmd, err.Error())
			}
			_, err = cmd.OutOrStdout().Write(result)
			return err
		},
	}
	cmd.Flags().StringVar(&input, "input", "", "local Aqua registry YAML")
	cmd.Flags().StringVar(&sourceHash, "source-sha256", "", "expected SHA-256 of the exact input bytes")
	cmd.Flags().StringVar(&revision, "revision", "", "operator-asserted 40-hex registry commit (not authenticated)")
	cmd.Flags().StringVar(&version, "version", "", "exact release tag")
	cmd.Flags().StringVar(&artifactHash, "artifact-sha256", "", "operator-supplied SHA-256 of the linux/amd64 artifact")
	for _, flag := range []string{"input", "source-sha256", "revision", "version", "artifact-sha256"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	return cmd
}

func translateAquaOffline(name string, raw []byte, sourceHash, revision, version, artifactHash string) ([]byte, error) {
	if err := config.ValidateCatalogName(name); err != nil {
		return nil, err
	}
	if len(raw) > aquaOfflineMaxBytes {
		return nil, fmt.Errorf("aqua input exceeds 1 MiB")
	}
	if !aquaOfflineHash.MatchString(sourceHash) || !aquaOfflineHash.MatchString(artifactHash) || !aquaOfflineRevision.MatchString(revision) {
		return nil, fmt.Errorf("source and artifact hashes must be 64 lowercase hex digits and revision must be 40 lowercase hex digits")
	}
	sum := sha256.Sum256(raw)
	if fmt.Sprintf("%x", sum) != sourceHash {
		return nil, fmt.Errorf("input SHA-256 mismatch")
	}
	if !isConcreteAquaVersion(version) || !aquaOfflinePart.MatchString(version) {
		return nil, fmt.Errorf("version must be a concrete release tag")
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return nil, fmt.Errorf("invalid Aqua YAML: %w", err)
	}
	if err := validateAquaYAMLNode(&node, 0); err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	var doc aquaOfflineDocument
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("unsupported Aqua YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("multiple YAML documents are not supported")
	}
	if len(doc.Packages) != 1 {
		return nil, fmt.Errorf("exactly one Aqua package is required")
	}
	p := doc.Packages[0]
	if p.Type != "github_release" || !aquaOfflinePart.MatchString(p.RepoOwner) || !aquaOfflinePart.MatchString(p.RepoName) {
		return nil, fmt.Errorf("only public GitHub release entries with simple repository names are supported")
	}
	if p.Checksum.Type != "github_release" || p.Checksum.Algorithm != "sha256" || p.Checksum.FileFormat != "raw" || p.Checksum.Asset == "" {
		return nil, fmt.Errorf("unsupported upstream checksum metadata")
	}
	allowed := false
	for _, env := range p.SupportedEnvs {
		switch env {
		case "all", "linux", "linux/amd64":
			allowed = true
		case "darwin", "windows", "darwin/amd64", "darwin/arm64", "linux/arm64", "windows/amd64", "windows/arm64":
		default:
			return nil, fmt.Errorf("unsupported supported_envs value %q", env)
		}
	}
	if !allowed {
		return nil, fmt.Errorf("linux/amd64 is not explicitly supported")
	}
	for key, value := range p.Replacements {
		if (key != "amd64" && key != "arm64") || !aquaOfflinePart.MatchString(value) {
			return nil, fmt.Errorf("unsupported replacement %q", key)
		}
	}
	arch := "amd64"
	if p.Replacements[arch] != "" {
		arch = p.Replacements[arch]
	}
	expand := func(value string) (string, error) {
		value = strings.ReplaceAll(value, "{{.Version}}", version)
		value = strings.ReplaceAll(value, "{{.Arch}}", arch)
		value = strings.ReplaceAll(value, "{{.OS}}", "linux")
		if strings.ContainsAny(value, "{}") {
			return "", fmt.Errorf("unsupported template in %q", value)
		}
		return value, nil
	}
	asset, err := expand(p.Asset)
	if err != nil || !aquaOfflinePart.MatchString(asset) || !strings.HasSuffix(asset, ".tgz") {
		return nil, fmt.Errorf("unsupported archive asset %q", p.Asset)
	}
	checksumAsset, err := expand(strings.ReplaceAll(p.Checksum.Asset, "{{.Asset}}", asset))
	if err != nil || !aquaOfflinePart.MatchString(checksumAsset) {
		return nil, fmt.Errorf("unsupported checksum asset %q", p.Checksum.Asset)
	}
	if len(p.Files) == 0 {
		return nil, fmt.Errorf("explicit archive files are required")
	}
	header, err := scaffoldRecipeHeader(name, p.Description, []string{"http"})
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Input SHA-256 verified: %s\n# Registry revision asserted by operator (not verified): %s\n# Coverage: linux/amd64 only; Aqua may support more platforms.\n# Artifact SHA-256 is operator-supplied, not publisher-authenticated.\n# Literal verification is required here even if Aqua checksum is disabled; upstream sidecar %s is not used.\n# Source selection uses a direct GitHub release URL, not Aqua resolution; release tags can move.\n# User-scope installation is a depengine policy choice. Review asset and entrypoints before importing.\n", sourceHash, revision, checksumAsset)
	out.WriteString("# method_only = [\"http\"] excludes native and other fallback methods unless deliberately changed.\n")
	out.WriteString(header)
	fmt.Fprintf(&out, "\n[packages.%q.http]\nurl = %q\nchecksum = %q\nscope = \"user\"\nwhen = { os = [\"linux\"], arch = [\"x86_64\"] }\n", name, "https://github.com/"+p.RepoOwner+"/"+p.RepoName+"/releases/download/"+version+"/"+asset, "sha256:"+artifactHash)
	out.WriteString("entrypoints = {")
	seen := make(map[string]bool)
	for i, file := range p.Files {
		if !aquaOfflinePart.MatchString(file.Name) || seen[file.Name] {
			return nil, fmt.Errorf("invalid or duplicate entrypoint %q", file.Name)
		}
		seen[file.Name] = true
		path, err := expand(file.Src)
		if err != nil || path == "" {
			return nil, fmt.Errorf("unsupported entrypoint source %q", file.Src)
		}
		for _, component := range strings.Split(path, "/") {
			if !aquaOfflinePart.MatchString(component) {
				return nil, fmt.Errorf("unsafe entrypoint source %q", file.Src)
			}
		}
		if i != 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(&out, "%q = %q", file.Name, path)
	}
	out.WriteString(" }\n")
	return validateScaffoldRecipe(name, []byte(out.String()))
}
