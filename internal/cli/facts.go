package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

// factFlags are the flags that draw and html share for facts about resources.
type factFlags struct {
	changes, drift bool
	state, cost    string
}

const factHelp = `--changes shows what the plan does with each resource: create, update, replace or
delete. It is of use with a plan file made with your state; what gocasso plans
itself does not know your state, so there everything is created.

--state adds the deployed values from a Terraform state. gocasso does not fetch
it: save the output of terraform state pull or terraform show -json. With
--drift, it is compared with the plan.

--cost adds monthly costs from the output of infracost breakdown --format json.`

func (x *factFlags) add(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&x.changes, "changes", false, "show what the plan does with each resource")
	f.StringVar(&x.state, "state", "", "Terraform state `file` with the deployed values to show")
	f.BoolVar(&x.drift, "drift", false, "show where the state differs from the plan; needs --state")
	f.StringVar(&x.cost, "cost", "", "`file` with costs (infracost breakdown --format json)")
}

func (x *factFlags) check() error {
	if x.drift && x.state == "" {
		return &usageError{errors.New("--drift requires --state")}
	}
	return nil
}

func (x *factFlags) any() bool { return x.changes || x.state != "" || x.cost != "" }

// page reads the facts and prints what there is to say about them.
func (x *factFlags) page(ctx context.Context, c *compiled, opt engine.PageOptions) (*engine.Page, error) {
	opt.Changes, opt.StateFile, opt.Drift, opt.CostFile, opt.WorkDir = x.changes, x.state, x.drift, x.cost, c.workDir
	page, notes, err := engine.NewPage(ctx, c.state, opt)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		c.out.note(n)
	}
	return page, nil
}
