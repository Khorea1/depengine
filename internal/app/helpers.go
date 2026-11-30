package app

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/validate"
)

type ExitError struct {
	Code int
}

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

func exitWithCode(code int) error { return &ExitError{Code: code} }

// schemaNotFoundGuidance is the single next step for a missing project
// schema. Every schema-consuming command prints it verbatim.
const schemaNotFoundGuidance = "Run 'depengine init' to create one, or point --schema to an existing file."

// schemaNotFoundError is the canonical missing-schema diagnostic. Keeping one
// type and one exit code means scripts and humans see the same answer no
// matter which command surfaced the condition.
type schemaNotFoundError struct{ path string }

func (e *schemaNotFoundError) Error() string {
	return fmt.Sprintf("schema %s not found", e.path)
}

// Unwrap exposes the missing file as os.ErrNotExist for callers that still
// classify with errors.Is.
func (e *schemaNotFoundError) Unwrap() error { return os.ErrNotExist }

func schemaNotFound(path string) error { return &schemaNotFoundError{path: path} }

// presentSchemaLoadError renders a failed project load. A missing schema gets
// the canonical message, guidance, and exit code 2 on every command; other
// failures keep their existing classification. jsonMode emits the same
// validation object `validate --json` uses, so machine consumers parse one
// shape.
func presentSchemaLoadError(err error, jsonMode bool) error {
	return presentSchemaLoadErrorFor("error", err, jsonMode)
}

// presentSchemaLoadErrorFor is presentSchemaLoadError with the command name
// carried into the machine-output envelope.
func presentSchemaLoadErrorFor(command string, err error, jsonMode bool) error {
	var missing *schemaNotFoundError
	if !errors.As(err, &missing) {
		log.Default.Error("load schema", "error", err)
		return exitWithCode(exitCodeForError(err))
	}
	if jsonMode {
		out := jsonOutput{Errors: []validate.ValidationError{{
			Code:    validate.ErrSchemaNotFound,
			Field:   "schema",
			Message: missing.Error(),
		}}}
		if encErr := writeMachineOutput(os.Stdout, command, out); encErr != nil {
			fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", encErr)
			return exitWithCode(3)
		}
		return exitWithCode(2)
	}
	fmt.Fprintf(os.Stderr, "error: %s\n", missing.Error())
	fmt.Fprintf(os.Stderr, "%s\n", schemaNotFoundGuidance)
	return exitWithCode(2)
}

// confirmationAccepted centralizes the non-interactive part of confirmation
// prompts so command workflows can test it without spawning the CLI binary.
func confirmationAccepted(input io.Reader) bool {
	line, _ := bufio.NewReader(input).ReadBytes('\n')
	answer := bytes.TrimSpace(line)
	return bytes.Equal(bytes.ToLower(answer), []byte("y")) ||
		bytes.Equal(bytes.ToLower(answer), []byte("yes"))
}

func exitCodeForError(err error) int {
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code
	}
	var selectionErr *config.OptionalSelectionError
	if errors.As(err, &selectionErr) {
		return 2
	}
	var schemaErr *config.ParseSchemaError
	if errors.As(err, &schemaErr) {
		return 2
	}
	var catalogErr *config.CatalogError
	if errors.As(err, &catalogErr) {
		return 2
	}
	return 3
}

// printNextStep writes one contextual follow-up to stderr. Machine-readable
// and quiet runs stay clean so scripts and the per-tool detail view are not
// polluted by guidance.
func printNextStep(cs *cliStyle, quiet, jsonMode bool, hint string) {
	if quiet || jsonMode || hint == "" {
		return
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, cs.dim("Next: "+hint))
}

// catalogCountText formats the catalog layer's recipe count for diagnostics.
func catalogCountText(n int) string {
	if n == 1 {
		return "1 recipe"
	}
	return fmt.Sprintf("%d recipes", n)
}
