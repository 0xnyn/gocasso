package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const graphLong = `graph writes the architecture graph as JSON, in the .tvg.json format. draw takes
that file as its source, and you can edit it.

` + sourceHelp + `

A graph file is written in its normal form: nodes sorted, targets that are not
listed as nodes added, a node that sits in several nested boxes listed only in
the innermost, and TerraVision's own types under their tv_ names.

The JSON goes to stdout, or with --outfile to a file and nothing to stdout.
Progress and warnings go to stderr, so the output can be piped.`

const graphExample = `  gocasso graph --source ./infra | jq 'keys'
  gocasso graph --source ./infra --mockcreds --outfile architecture
  gocasso graph --source ./infra --show-services
  gocasso graph --source architecture.tvg.json --outfile normalized.tvg.json`

type graphOptions struct {
	sourceFlags
	outfile      string
	showServices bool
}

func newGraphCommand(name string) *cobra.Command {
	var o graphOptions
	cmd := &cobra.Command{
		Use:     name,
		Short:   "Write the architecture graph as JSON",
		Long:    graphLong,
		Example: graphExample,
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return unlessPreviewed(runGraph(cmd.Context(), cmd, &o))
		},
	}
	o.add(cmd)
	o.addAI(cmd)
	o.addDebug(cmd)
	f := cmd.Flags()
	f.StringVar(&o.outfile, "outfile", "",
		"write to this `file`; .tvg.json, or .json with --show-services, is added unless the name ends in .json")
	f.BoolVar(&o.showServices, "show-services", false, "write only the sorted list of resource types")
	return cmd
}

func runGraph(ctx context.Context, cmd *cobra.Command, o *graphOptions) error {
	if err := o.check(cmd); err != nil {
		return err
	}
	if cmd.Flags().Changed("outfile") {
		if err := checkOutfile(o.outfile); err != nil {
			return err
		}
	}
	if o.showServices && o.aiBackend != "" {
		return &usageError{errors.New("--ai-annotate has no use with --show-services")}
	}
	c, err := o.compile(ctx, cmd)
	if err != nil {
		return err
	}
	data, err := engine.ExportGraph(c.state, o.showServices)
	if err != nil {
		return fmt.Errorf("%s: %w", o.origin(), err)
	}
	if o.outfile == "" {
		if _, err := cmd.OutOrStdout().Write(append(data, '\n')); err != nil {
			return fmt.Errorf("write graph: %w", err)
		}
		return nil
	}
	file := filepath.Clean(outfileName(o.outfile, o.showServices))
	if err := os.WriteFile(file, data, 0o644); err != nil { //nolint:gosec // a graph is for sharing
		return fmt.Errorf("write graph: %w", err)
	}
	if ending := engine.GraphEnding; !o.showServices && strings.HasSuffix(file, ending) {
		dropAnnotations(c.out, file, ending, o.annotate)
	}
	c.out.say("Wrote " + file)
	return nil
}

// outfileName adds the extension TerraVision adds.
func outfileName(name string, services bool) string {
	switch {
	case strings.HasSuffix(strings.ToLower(name), ".json"):
		return name
	case services:
		return name + ".json"
	default:
		return name + ".tvg.json"
	}
}
