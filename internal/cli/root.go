package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/version"
)

const rootLong = `gocasso visualizes your Terraform infrastructure. Explore your cloud
architecture through interactive diagrams, shareable PNGs, and editable draw.io
files.

It plans your code with Terraform or OpenTofu, works out what contains what and
what connects to what, and draws it as PNG, SVG, PDF, draw.io or an interactive
page. It also draws plans made elsewhere and graphs written by hand, for which
nothing else has to be installed.

Exit codes:
  0    success
  1    the command failed, or doctor found a problem
  2    the command line was wrong; nothing was done
  3    validate found errors in the file, or it is not JSON or YAML
  130  interrupted, by Ctrl+C or a signal to stop`

// Main runs gocasso with the given arguments, which exclude the program name,
// and returns the process exit code.
//
// Whoever owns the process should cancel ctx on an interrupt: that stops
// Terraform and its providers too.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	defer func() {
		// Go's own exit code for a panic is 2, which means something else here.
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "Error: internal error: %v\nThis is a bug in gocasso. Please report it with the lines below: "+
				"https://github.com/0xnyn/gocasso/issues\n\n%s", r, debug.Stack())
			code = ExitFailure
		}
	}()
	root := NewRootCommand() //nolint:contextcheck // cobra hands ctx to the commands
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	cmd, err := root.ExecuteContextC(ctx)
	if err != nil && ctx.Err() != nil {
		// What failed as a consequence is of no interest.
		_, _ = fmt.Fprintln(stderr, "Interrupted.")
		return ExitInterrupted
	}
	if err != nil {
		// Flags are read first, so a command that does not exist would be reported
		// as one of its flags.
		if cmd == root && exitCode(err) == ExitUsage && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			if unknown := knownCommand(root, args[:1]); unknown != nil {
				err = unknown
			}
		}
		reportError(stderr, cmd, err)
	}
	return exitCode(err)
}

// NewRootCommand builds the whole command tree. Each call returns a new tree, so
// callers share no state.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "gocasso",
		Short: "Visualize your Terraform infrastructure",
		Long:  rootLong,
		Args:  knownCommand,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },

		// Errors are printed once, by Main, to stderr.
		SilenceErrors: true,
		SilenceUsage:  true,

		Version: version.Get().Version, // for --version, as TerraVision has it
	}
	root.SetVersionTemplate("gocasso {{.Version}}\n")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		// The rest of the message has the value and the flag.
		return &usageError{errors.New(parseError.ReplaceAllString(err.Error(), "not a number"))}
	})
	// TerraVision writes --show_services; an underscore is as good as a hyphen.
	root.SetGlobalNormalizationFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		return pflag.NormalizedName(strings.ReplaceAll(name, "_", "-"))
	})
	root.AddCommand(
		newDrawCommand(systemOpener{}),
		alsoCalled(newHTMLCommand("html", systemOpener{}), "visualize", "visualise"),
		hidden(newHTMLCommand("visualise", systemOpener{})), // TerraVision's name for it
		newGraphCommand("graph"),
		hidden(newGraphCommand("graphdata")), // TerraVision's name for it
		newExplainCommand(),
		newCorrectionsCommand(),
		newValidateCommand(),
		newMCPCommand(),
		newDoctorCommand(),
		newIconsCommand(),
		newVersionCommand(),
	)
	root.SetHelpCommand(newHelpCommand(root))
	root.InitDefaultCompletionCmd()
	for _, cmd := range root.Commands() {
		if cmd.Name() == "completion" {
			cmd.Args = knownCommand
			cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		}
	}
	return root
}

// alsoCalled adds names for which a command is suggested.
func alsoCalled(cmd *cobra.Command, names ...string) *cobra.Command {
	cmd.SuggestFor = names
	return cmd
}

// parseError is what package strconv says about a flag's value.
var parseError = regexp.MustCompile(`strconv\.\w+: parsing "[^"]*": (invalid syntax|value out of range)`)

// newHelpCommand is Cobra's, but a subject that does not exist is a mistake.
func newHelpCommand(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		RunE: func(_ *cobra.Command, args []string) error {
			cmd, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 {
				return &usageError{fmt.Errorf("there is no command %q to give help about", strings.Join(args, " "))}
			}
			cmd.InitDefaultHelpFlag()
			return cmd.Help()
		},
	}
}

// hidden keeps a command out of help and documentation.
func hidden(cmd *cobra.Command) *cobra.Command {
	cmd.Hidden = true
	return cmd
}

// knownCommand rejects anything Cobra could not match to a subcommand.
func knownCommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2
	}
	if s := cmd.SuggestionsFor(args[0]); len(s) > 0 {
		msg += "; did you mean " + strings.Join(s, " or ") + "?"
	}
	return &usageError{errors.New(msg)}
}

// usageArgs makes a failed argument check count as a usage error. Every command
// wraps its Args with it.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return &usageError{err}
		}
		return nil
	}
}

// reportError tells the user what went wrong. If stderr itself cannot be
// written there is nowhere left to say so; the exit code still carries it.
func reportError(stderr io.Writer, cmd *cobra.Command, err error) {
	_, _ = fmt.Fprintf(stderr, "Error: %v\n", err)
	if advice := engine.Advice(err); advice != "" {
		_, _ = fmt.Fprintf(stderr, "\n%s\n", advice)
	}
	if exitCode(err) == ExitUsage {
		// Not all the flags: the message would scroll away.
		_, _ = fmt.Fprintf(stderr, "\nUsage:\n  %s\n\nSee \"%s --help\".\n", cmd.UseLine(), cmd.CommandPath())
	}
}
