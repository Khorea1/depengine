package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// UsageError marks an argument-validation failure. Cobra's built-in arity
// errors are plain errors: with SilenceErrors they reach main as a bare
// message and exit 1, indistinguishable from a runtime failure. A usage error
// exits 2 and carries the command's usage line and examples.
type UsageError struct {
	err   error
	usage string
}

func (e *UsageError) Error() string { return e.err.Error() }
func (e *UsageError) Unwrap() error { return e.err }

// ExitCode is the process exit status for a command-line usage mistake.
func (e *UsageError) ExitCode() int { return 2 }

// UsageText is the rendered usage block main prints after the message.
func (e *UsageError) UsageText() string { return e.usage }

// wrapUsageValidation converts argument-validation failures into UsageError
// for every command that declares an Args validator. The original validator
// stays authoritative; only its error is classified.
func wrapUsageValidation(root *cobra.Command) {
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.Args != nil {
			original := cmd.Args
			cmd.Args = func(c *cobra.Command, args []string) error {
				err := original(c, args)
				if err == nil {
					return nil
				}
				var exitErr *ExitError
				if errors.As(err, &exitErr) {
					return err
				}
				return &UsageError{err: err, usage: usageText(c)}
			}
		}
		for _, child := range cmd.Commands() {
			walk(child)
		}
	}
	walk(root)
}

func usageText(cmd *cobra.Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage:\n  %s\n", cmd.UseLine())
	if examples := strings.Trim(cmd.Example, "\n"); examples != "" {
		b.WriteString("\nExamples:\n")
		b.WriteString(examples)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "\nRun '%s --help' for more information.\n", cmd.CommandPath())
	return b.String()
}
