package app

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// A wrong argument count is a usage error: it must be distinguishable from a
// runtime failure so main can print the command's usage and exit 2.
func TestArityErrorsCarryUsageAndExitTwo(t *testing.T) {
	setEnglishLocale(t)
	for _, tc := range []struct {
		name      string
		args      []string
		wantUsage string
	}{
		{name: "import without file", args: []string{"import"}, wantUsage: "depengine import <recipe.toml>"},
		{name: "why with two tools", args: []string{"why", "fd", "extra"}, wantUsage: "depengine why [tool]"},
		{name: "why --all with a tool", args: []string{"why", "--all", "fd"}, wantUsage: "depengine why [tool]"},
		{name: "validate with an argument", args: []string{"validate", "extra"}, wantUsage: "depengine validate"},
		{name: "forget without a tool", args: []string{"forget"}, wantUsage: "depengine forget <tool>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newRootCmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			var usageErr *UsageError
			if !errors.As(err, &usageErr) {
				t.Fatalf("Execute(%v) error = %v, want *UsageError", tc.args, err)
			}
			if usageErr.ExitCode() != 2 {
				t.Fatalf("ExitCode() = %d, want 2", usageErr.ExitCode())
			}
			usage := usageErr.UsageText()
			if !strings.Contains(usage, "Usage:\n  "+tc.wantUsage) {
				t.Fatalf("usage = %q, want the %q usage line", usage, tc.wantUsage)
			}
			if !strings.Contains(usage, "Examples:\n") || !strings.Contains(usage, "--help") {
				t.Fatalf("usage = %q, want examples and the help hint", usage)
			}
			if usageErr.Error() == "" {
				t.Fatal("usage error has no message")
			}
		})
	}
}

// Runtime exit errors must not be reclassified as usage failures.
func TestUsageWrapperLeavesRuntimeErrorsAlone(t *testing.T) {
	cmd := newRootCmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"why", "--schema", t.TempDir() + "/missing.toml", "fd"})
	err := cmd.Execute()
	var usageErr *UsageError
	if err == nil || errors.As(err, &usageErr) {
		t.Fatalf("missing schema error = %v, want a non-usage runtime error", err)
	}
}
