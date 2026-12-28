package cli

import "errors"

// Exit codes are part of the public interface: scripts depend on them. Adding
// one is a feature; changing the meaning of one is a breaking change.
const (
	// ExitOK means the command did what was asked.
	ExitOK = 0
	// ExitFailure means the command was understood but could not be completed.
	ExitFailure = 1
	// ExitUsage means the command line was wrong: an unknown command or flag,
	// or invalid arguments. Nothing was attempted.
	ExitUsage = 2
	// ExitInvalid means that validate read the file and found errors in it, or no
	// JSON or YAML. A file it cannot read at all is an ExitFailure.
	ExitInvalid = 3
	// ExitInterrupted means that the user or the system stopped the command: 128
	// and the number of SIGINT, as shells have it, also for other signals.
	ExitInterrupted = 130
)

// usageError marks a mistake in the command line. It is reported together with
// the usage text of the command concerned, and exits with ExitUsage.
type usageError struct{ err error }

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// invalidError says that a checked file has errors, and exits with ExitInvalid.
type invalidError struct{ err error }

func (e *invalidError) Error() string { return e.err.Error() }
func (e *invalidError) Unwrap() error { return e.err }

// exitCode maps the result of a command to a process exit code.
func exitCode(err error) int {
	var usage *usageError
	var invalid *invalidError
	switch {
	case err == nil:
		return ExitOK
	case errors.As(err, &usage):
		return ExitUsage
	case errors.As(err, &invalid):
		return ExitInvalid
	default:
		return ExitFailure
	}
}
