package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/mcpserver"
)

const mcpLong = `mcp serves gocasso to AI assistants over the Model Context Protocol. An
assistant starts it as a program of its own and talks to it on standard input
and output; it listens on no port. Messages for people go to stderr.

Diagrams are written to the folder given with --output-dir. A diagram replaces
an earlier one of the same name only if gocasso made it and nobody has edited it
since; otherwise the new one gets a number. Relative paths in requests start
from the folder in which the server was started.

Without --output-dir that is the folder in which the server was started. If
that is the root folder, as for some desktop apps, or if --output-dir is empty,
it is Documents/gocasso in your home folder.

GOCASSO_TIMEOUT_MINUTES limits each request (default 20, 0 for no limit).

With --redact strict, or GOCASSO_REDACT=strict, every diagram, page and graph has
names, but no other texts from the plan or the code. A request can ask for that
itself, and cannot turn it off.`

const mcpExample = `  gocasso mcp --output-dir ./diagrams
  claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams`

func newMCPCommand() *cobra.Command {
	var outputDir, transport, redact string
	cmd := &cobra.Command{
		Use:     "mcp",
		Short:   "Serve diagrams to AI assistants (MCP)",
		Long:    mcpLong,
		Example: mcpExample,
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if transport != mcpserver.Transport {
				return &usageError{fmt.Errorf("unsupported transport %q; only %s is supported", transport, mcpserver.Transport)}
			}
			if _, err := engine.ParseRedact(redact); err != nil {
				return &usageError{err}
			}
			if _, err := engine.RedactFrom(os.Environ()); err != nil {
				return &usageError{err}
			}
			return runMCP(cmd.Context(), cmd, outputDir, redact)
		},
	}
	f := cmd.Flags()
	f.StringVar(&outputDir, "output-dir", "", "write diagrams to this `folder` (default the current one)")
	f.StringVar(&redact, "redact", "", "`mode` of hiding for all requests: standard, or strict, which shows names but no other texts of a plan or of code; a request can only ask for more (default standard)")
	f.StringVar(&transport, "transport", mcpserver.Transport, "how to talk to the client; only stdio")
	return cmd
}

func runMCP(ctx context.Context, cmd *cobra.Command, outputDir, redact string) error {
	launchDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("find the current folder: %w", err)
	}
	timeout, _, err := engine.ReadLimits(os.Environ())
	if err != nil {
		return &usageError{err}
	}
	log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
	home, _ := os.UserHomeDir() // without one, ~ is not expanded
	index := ""
	if cache, err := os.UserCacheDir(); err == nil {
		index = filepath.Join(cache, "gocasso", "mcp")
	}
	server, err := mcpserver.New(mcpserver.Config{
		LaunchDir: launchDir, OutputDir: mcpOutputDir(outputDir, cmd.Flags().Changed("output-dir"), launchDir, home), IndexDir: index, Home: home, Redact: redact,
		Environ: os.Environ(), Timeout: timeout, Logger: log,
		Opener: mcpserver.Desktop{System: runtime.GOOS, WSL: os.Getenv("WSL_DISTRO_NAME") != ""},
	})
	if err != nil {
		return err
	}
	defer server.Close()

	// Only the protocol may use standard output. Whatever else in the process
	// prints there goes to stderr instead of breaking the connection.
	out := cmd.OutOrStdout()
	if stdout := os.Stdout; out == stdout {
		os.Stdout = os.Stderr
		defer func() { os.Stdout = stdout }()
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("serving MCP on stdio", "output_dir", server.OutputDir())
	if err := server.Run(ctx, cmd.InOrStdin(), out); err != nil && ctx.Err() == nil {
		return fmt.Errorf("MCP server: %w", err)
	}
	return nil
}

// mcpOutputDir makes up for apps that hand on an empty setting, or one they did
// not fill in, and for those that start programs in the root folder, where
// nobody can write. Diagrams then go to a folder in the user's documents.
func mcpOutputDir(dir string, given bool, launchDir, home string) string {
	unset := given && (strings.TrimSpace(dir) == "" || strings.HasPrefix(dir, "${"))
	inRoot := !given && filepath.Dir(launchDir) == launchDir
	if home != "" && (unset || inRoot) {
		return filepath.Join(home, "Documents", "gocasso")
	}
	return dir
}
