package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
)

func newAddCmd() *cobra.Command {
	var path string
	var dryRun bool
	cmd := &cobra.Command{
		Use:     "add <tool> [tool...]",
		Short:   "Declare tools in an existing project schema",
		Long:    "Declare tool identities without choosing an installation method or installing them. Recipes and manifests can supply methods; otherwise the declaration will not install anything. Existing declarations are kept. Review the result with why before installing.",
		Example: "  depengine add bat ripgrep\n  depengine add bat --dry-run\n  depengine add bat --schema project/schema.toml",
		GroupID: groupManage,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, names []string) error {
			if err := addTools(path, names, dryRun, cmd); err != nil {
				if _, writeErr := fmt.Fprintf(cmd.ErrOrStderr(), "error: %v\n", err); writeErr != nil {
					return fmt.Errorf("report error %w: %w", err, writeErr)
				}
				return exitWithCode(1)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "schema", config.DefaultSchemaFilename, "existing project schema to update")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the resulting schema without writing it")
	return cmd
}

func addTools(path string, names []string, dryRun bool, cmd *cobra.Command) error {
	for _, name := range names {
		if !toolNameRegex.MatchString(name) || name == "simple" {
			return fmt.Errorf("invalid tool name %q", name)
		}
	}
	if filepath.Ext(path) == ".lua" {
		return fmt.Errorf("add only edits TOML; append the names to the Lua tools list in %s", path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect schema %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("schema %s is not a regular file", path)
	}
	original, err := os.ReadFile(path) // #nosec G304 -- explicit user-selected schema
	if err != nil {
		return fmt.Errorf("read schema %s: %w", path, err)
	}
	parsed, err := config.ParseProjectSchema(path, map[string]string{})
	if err != nil {
		return fmt.Errorf("parse schema %s: %w", path, err)
	}
	var additions strings.Builder
	for _, name := range names {
		if _, ok := parsed.Tools[name]; ok {
			continue
		}
		// Remember repeated arguments without changing the parsed tool data.
		parsed.Tools[name] = nil
		fmt.Fprintf(&additions, "\n[tools.%s]\n", tomlKeyPart(name))
	}
	if additions.Len() == 0 {
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "All requested tools are already declared; nothing changed."); err != nil {
			return err
		}
		if dryRun {
			_, err = cmd.OutOrStdout().Write(original)
		}
		return err
	}
	result := append([]byte(nil), original...)
	if len(result) > 0 && result[len(result)-1] != '\n' {
		result = append(result, '\n')
	}
	result = append(result, additions.String()...)
	var document map[string]any
	if err := toml.Unmarshal(result, &document); err != nil {
		return fmt.Errorf("cannot add tables to this schema without restructuring it: %w", err)
	}
	if dryRun {
		_, err = cmd.OutOrStdout().Write(result)
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".depengine-schema-*")
	if err != nil {
		return fmt.Errorf("stage schema: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(result); err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("stage schema: %w", err)
	}
	current, err := os.ReadFile(path) // #nosec G304 -- explicit user-selected schema
	if err != nil {
		return fmt.Errorf("re-read schema: %w", err)
	}
	if !bytes.Equal(original, current) {
		return fmt.Errorf("schema changed while adding tools; retry")
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace schema: %w", err)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated %s. These declarations select no install method; without a recipe, manifest, or explicit method they will not install anything.\nRun 'depengine why <tool> --fields' with the same --schema path to review the effective configuration.\n", path)
	return err
}
