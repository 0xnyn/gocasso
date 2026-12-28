package tfexec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// defaultGrace is the time between asking an engine to stop and killing it with
// all providers. Both engines wait for a data source that is being read, so
// most of the time it is used up.
const defaultGrace = 2 * time.Second

// Error is a command of the engine that failed.
type Error struct {
	// Message is the reference's text for the command.
	Message string
	// Args is the command line, the program first.
	Args []string
	// ExitCode is -1 if the engine was killed or did not start.
	ExitCode int
	// Stdout and Stderr are what it printed. Paths in them are those of the
	// user's source, not of the overlay.
	Stdout, Stderr string
	// Err is the cause: the context's error if that ended the command.
	Err error
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(e.Message)
	if errors.Is(e.Err, context.DeadlineExceeded) {
		b.WriteString("\nStopped: the time limit was reached.")
	} else if e.ExitCode < 0 && e.Err != nil {
		fmt.Fprintf(&b, "\n%v", e.Err)
	}
	if details := strings.TrimSpace(e.Stderr); details != "" {
		b.WriteString("\nDetails: " + details)
	}
	if missing := e.MissingVariables(); len(missing) > 0 {
		b.WriteString("\n" + missingVariableHint(missing))
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Err }

var (
	variableNotSet  = regexp.MustCompile(`input variable "([^"]+)" is not set`)
	variableNoValue = regexp.MustCompile(`(?s)No value for required variable.*?variable "([^"]+)"`)
)

// MissingVariables is _missing_variables: the root module's variables that had
// no value (upstream's issue #209), in the order the engine names them.
func (e *Error) MissingVariables() []string {
	for _, pattern := range []*regexp.Regexp{variableNotSet, variableNoValue} {
		var names []string
		for _, m := range pattern.FindAllStringSubmatch(e.Stderr+e.Stdout, -1) {
			if !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
		}
		if names != nil {
			return names
		}
	}
	return nil
}

func missingVariableHint(names []string) string {
	return "\nRequired variable(s) with no value: " + strings.Join(names, ", ") + "\n" +
		"gocasso runs Terraform non-interactively, so it cannot prompt for values. Supply them using any of:\n" +
		"  gocasso draw --source <path> --varfile <file.tfvars>\n" +
		"  a terraform.tfvars or *.auto.tfvars file in the source directory\n" +
		fmt.Sprintf(`  environment variables, e.g. export TF_VAR_%s="value"`, names[0])
}

// runner runs an engine, or another program such as Terragrunt.
type runner struct {
	engine Engine
	dir    string
	env    *environment
	grace  time.Duration
	// stream receives everything the program prints for people, as it comes.
	stream io.Writer
	// clean maps paths in the output; nil leaves them.
	clean func([]byte) []byte
}

// run runs one command and returns what it printed. The program cannot ask for
// input: its standard input is empty.
//
// It returns when the program has ended and, after a cancellation, everything
// that it started.
func (r runner) run(ctx context.Context, streamStdout bool, args ...string) (stdout, stderr []byte, err error) {
	command := append([]string{r.engine.Path}, args...)
	if err := ctx.Err(); err != nil {
		return nil, nil, &Error{Args: command, ExitCode: -1, Err: err}
	}
	//nolint:gosec // running the user's engine is the purpose
	cmd := exec.CommandContext(ctx, r.engine.Path, args...)
	cmd.Dir, cmd.Env = r.dir, r.env.list()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if r.stream != nil {
		shared := &lockedWriter{w: r.stream}
		cmd.Stderr = io.MultiWriter(&errs, shared)
		if streamStdout {
			cmd.Stdout = io.MultiWriter(&out, shared)
		}
	}
	grace := r.grace
	if grace <= 0 {
		grace = defaultGrace
	}
	finish := isolate(cmd, grace)
	err = cmd.Run()
	finish()
	stdout, stderr = out.Bytes(), errs.Bytes()
	if r.clean != nil {
		stdout, stderr = r.clean(stdout), r.clean(stderr)
	}
	if err == nil {
		return stdout, stderr, nil
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return stdout, stderr, &Error{Args: command, ExitCode: code, Stdout: string(stdout), Stderr: string(stderr), Err: err}
}

// output runs a command whose standard output is data.
func (r runner) output(ctx context.Context, args ...string) ([]byte, error) {
	stdout, _, err := r.run(ctx, false, args...)
	return stdout, err
}

// text runs a command whose standard output is for people.
func (r runner) text(ctx context.Context, args ...string) error {
	_, _, err := r.run(ctx, true, args...)
	return err
}

// explain gives a failed command the reference's message.
func explain(err error, format string, args ...any) error {
	var e *Error
	if errors.As(err, &e) {
		e.Message = fmt.Sprintf(format, args...)
	}
	return err
}
