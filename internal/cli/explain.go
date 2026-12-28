package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const explainLong = `explain says why something is in the diagram, or what became of a resource that is
not: which step added, merged, copied, renamed or removed it, and for which
reason. It reads the source like draw and draws nothing.

Name a resource by its Terraform address, a node by its name in the output of
gocasso graph, or a link as "a -> b". An address without a number means all its
copies, and one without an index all instances. The path of a module, such as
module.network, lists the resources in it. Quote what has brackets or an arrow, so that the shell leaves it alone.

The answers go to stdout. For a name that nothing has, similar ones are listed
on stderr; the other names are answered all the same, and the exit code is 1.

` + sourceHelp

func newExplainCommand() *cobra.Command {
	var s sourceFlags
	cmd := &cobra.Command{
		Use:   "explain <address>...",
		Short: "Say why a resource or link is in the diagram, or not",
		Long:  explainLong,
		Example: `  gocasso explain aws_lb.main --source ./infra
  gocasso explain 'aws_subnet.private[0]' --source tfdata.json
  gocasso explain 'aws_wafv2_web_acl.waf -> aws_lb.main' --source ./infra --mockcreds
  gocasso explain aws_instance.web --source ./live --stack-plans ./plans`,
		Args: usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error { return runExplain(cmd.Context(), cmd, &s, args) },
	}
	s.add(cmd)
	s.addDebug(cmd)
	return cmd
}

func runExplain(ctx context.Context, cmd *cobra.Command, s *sourceFlags, queries []string) error {
	if err := s.check(cmd); err != nil {
		return err
	}
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			return &usageError{errors.New("name a resource, a node or a link; an address is empty")}
		}
	}
	s.explain = true
	c, err := s.compile(ctx, cmd)
	if err != nil {
		return err
	}
	text, unknown := engine.Explain(c.report, queries...)
	if _, err := io.WriteString(cmd.OutOrStdout(), text); err != nil {
		return fmt.Errorf("print explanation: %w", err)
	}
	return unknown
}
