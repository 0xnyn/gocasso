package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const validateLong = `validate checks a graph file (.tvg.json) or an annotation file (.yml, .yaml) and
prints what is wrong with it.

Errors in a graph file are what the format does not allow. draw, html and graph
refuse such a file with the same messages, unless --correction KW-48=off or
--compat terravision tells them to make the best of it. The command prints the
errors, one per line, and exits with 3, also if the file is not JSON or YAML at
all. It exits with 1 if the file cannot be read. Warnings point out what would
draw differently from what was probably meant, and what would not be in the
picture at all; with warnings alone the file is
valid and the exit code is 0.

Errors in an annotation file are mistakes such as an unknown section or a flow
without steps. With --graph, the file is also checked against the graph file that
it is for: which labels, attributes and steps would not be drawn, and that it has
no section that a graph file does not take (add, remove, disconnect).`

func newValidateCommand() *cobra.Command {
	var graphFile string
	cmd := &cobra.Command{
		Use:   "validate <file>",
		Short: "Check a graph file or an annotation file",
		Long:  validateLong,
		Example: `  gocasso validate architecture.tvg.json
  gocasso validate terravision.yml
  gocasso validate flows.yml --graph architecture.tvg.json`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch strings.ToLower(filepath.Ext(args[0])) {
			case ".yml", ".yaml":
				report, err := engine.CheckAnnotations(args[0], graphFile)
				if errors.Is(err, engine.ErrNotYAML) {
					return &invalidError{err}
				}
				if err != nil {
					return err
				}
				return printReport(cmd, report.Text(), report.OK(), fmt.Sprintf("%s is not a valid annotation file", args[0]))
			}
			if graphFile != "" {
				return &usageError{errors.New("--graph is for annotation files (.yml, .yaml)")}
			}
			return validateGraph(cmd, args[0])
		},
	}
	cmd.Flags().StringVar(&graphFile, "graph", "", "graph `file` that the annotation file is for")
	return cmd
}

func validateGraph(cmd *cobra.Command, file string) error {
	_, limits, err := engine.ReadLimits(os.Environ())
	if err != nil {
		return &usageError{err}
	}
	report, err := engine.ValidateGraph(file, limits)
	if errors.Is(err, engine.ErrNotJSON) {
		return &invalidError{err}
	}
	if err != nil {
		return err
	}
	return printReport(cmd, report.Text(), report.OK(), fmt.Sprintf("%s is not a valid graph: %s", file, report.Summary()))
}

func printReport(cmd *cobra.Command, text string, ok bool, failure string) error {
	if _, err := io.WriteString(cmd.OutOrStdout(), text); err != nil {
		return fmt.Errorf("print report: %w", err)
	}
	if !ok {
		return &invalidError{errors.New(failure)}
	}
	return nil
}
