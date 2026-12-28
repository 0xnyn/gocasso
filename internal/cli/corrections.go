package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const correctionsLong = `corrections lists what gocasso does otherwise than TerraVision, because it takes
TerraVision's behaviour for a mistake. Those that are on by default apply to
every run on Terraform code, plan files and tfdata.json. Those that are off are
a matter of taste.

draw, html, graph and explain take --correction to switch one on or off, and
--compat terravision to switch all of them off. With --debug they say which ones
made a difference.`

func newCorrectionsCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "corrections",
		Short: "List the corrections gocasso applies, and whether each is on",
		Long:  correctionsLong,
		Example: `  gocasso corrections
  gocasso corrections --json | jq -r '.[] | select(.default | not) | .id'
  gocasso graph --source tfdata.json --correction KW-01=off
  gocasso draw --source ./infra --compat terravision`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			text, err := correctionsText(asJSON)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprint(cmd.OutOrStdout(), text); err != nil {
				return fmt.Errorf("print corrections: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "write JSON")
	return cmd
}

func correctionsText(asJSON bool) (string, error) {
	list := engine.ListCorrections()
	var b strings.Builder
	if asJSON {
		e := json.NewEncoder(&b)
		e.SetIndent("", "  ")
		err := e.Encode(list)
		return b.String(), err
	}
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tDEFAULT\tWHAT IT DOES\tWHAT IS WRONG") // a Builder takes everything
	for _, c := range list {
		state := "off"
		if c.Default {
			state = "on"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.ID, state, c.Summary, c.URL)
	}
	err := w.Flush()
	return b.String(), err
}
