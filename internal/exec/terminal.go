package exec

import (
	"errors"
	"fmt"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ghrelease"
)

// ErrInstallNotStarted is an adapter assertion that InstallResolved returned
// before starting any target mutation. Only use it when that fact is known
// independently of a subprocess exit status: a failed command, timeout, or
// observed absence does not prove that nothing was modified. The executor
// additionally checks that no pre-hook, prerequisite or configured source
// could have mutated the host before accepting fallback.
//
// This classification applies only to InstallResolved failures. Resolution
// errors are read-only and retain their own terminal/recoverable policy.
var ErrInstallNotStarted = errors.New("install did not start")

// ErrIntegrityMismatch identifies integrity verification failures where the
// downloaded bytes do not match the declared trust inputs (checksum,
// signature). It is terminal per the github-distributions contract: a bad
// checksum must never silently switch source to another method. Adapters
// signal it by returning *IntegrityError or by wrapping this sentinel with
// %w; the executor classifies with errors.Is/errors.As, never by text.
//
// NOTE for adapter authors (including a future internal/httpdownload pass):
// that package already defines its own mismatch error, which this package
// cannot import without an import cycle. Until the adapters wrap this
// sentinel, only errors explicitly marked with it (or *IntegrityError) take
// the terminal path; unmarked install failures after installer entry must
// stop, even when their error type is not terminal at read-only gates.
var ErrIntegrityMismatch = errors.New("integrity verification failed")

// IntegrityError is the typed terminal form of an integrity failure observed
// while installing one method candidate. Method names the failing candidate
// for diagnostics; Reason carries the human detail; Err carries the
// underlying cause when one exists.
type IntegrityError struct {
	Method string
	Reason string
	Err    error
}

func (e *IntegrityError) Error() string {
	if e == nil {
		return ErrIntegrityMismatch.Error()
	}
	detail := e.Reason
	if detail == "" && e.Err != nil {
		detail = e.Err.Error()
	}
	if detail == "" {
		detail = "integrity check failed"
	}
	if e.Method == "" {
		return fmt.Sprintf("%s: %s", ErrIntegrityMismatch, detail)
	}
	return fmt.Sprintf("%s: %s: %s", ErrIntegrityMismatch, e.Method, detail)
}

// Is classifies the failure without parsing diagnostic text.
func (e *IntegrityError) Is(target error) bool { return target == ErrIntegrityMismatch }

// Unwrap exposes the underlying cause, if any.
func (e *IntegrityError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// terminalError marks a method failure that must abort the tool instead of
// falling back to the next candidate. It wraps (never rewords) the cause so
// errors.As/errors.Is keep finding the original typed error through it.
type terminalError struct {
	err error
}

func (e *terminalError) Error() string { return e.err.Error() }
func (e *terminalError) Unwrap() error { return e.err }

// MarkTerminalMethodError wraps err so IsTerminalMethodError aborts the tool
// for it. Adapters use this for declaration defects discovered during host
// compatibility, which fallback must not hide.
func MarkTerminalMethodError(err error) error {
	if err == nil {
		return nil
	}
	return &terminalError{err: err}
}

// IsTerminalMethodError reports whether a method failure aborts the tool
// (terminal) or allows fallback to the next candidate (recoverable). This is
// the single classification point shared by the serial executor, lock
// resolution, state verification, and explanation: callers branch on this,
// never on error text.
//
// Terminal (abort the tool, never silent fallback):
//   - ambiguous distributions (*config.AmbiguousDistributionsError) and any
//     other distribution specialization failure (wrapped in terminalError by
//     specializeMethodForHost: an invalid effective configuration is a broken
//     manifest, not an unavailable package);
//   - asset resolution mismatch or invalid selectors from ghrelease
//     (zero/multiple catalog matches, uncompilable selector);
//   - integrity failures (*IntegrityError / ErrIntegrityMismatch).
//
// Recoverable (try the next method as before):
//   - ineligibility (no matching distribution, when mismatch) — these are not
//     errors at all, they skip;
//   - transport, API, and availability failures (fetch errors, missing
//     packages, unavailable adapters);
//   - anything unmarked at read-only gates, preserving pre-mutation fallback.
//
// InstallResolved errors have a stricter, phase-specific contract in
// installCandidate: unknown effects stop even for errors classified as
// recoverable here. Do not reuse this classifier to authorize a retry.
func IsTerminalMethodError(err error) bool {
	if err == nil {
		return false
	}
	var ambiguous *config.AmbiguousDistributionsError
	if errors.As(err, &ambiguous) {
		return true
	}
	var terminal *terminalError
	if errors.As(err, &terminal) {
		return true
	}
	var assetErr *ghrelease.AssetResolutionError
	if errors.As(err, &assetErr) {
		return true
	}
	if errors.Is(err, ghrelease.ErrNoAssetMatch) ||
		errors.Is(err, ghrelease.ErrAmbiguousAssetMatch) ||
		errors.Is(err, ghrelease.ErrInvalidAssetSelector) {
		return true
	}
	var integrityErr *IntegrityError
	if errors.As(err, &integrityErr) {
		return true
	}
	return errors.Is(err, ErrIntegrityMismatch)
}
