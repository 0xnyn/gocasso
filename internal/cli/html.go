package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const htmlLong = `html writes an interactive diagram: one HTML file that needs no network and no
server. Zoom, search, and click a resource for its attributes and connections.

` + sourceHelp + `

A graph file has no attributes, so its page shows only names and connections,
besides what --state, --cost and --findings add.

Sensitive values do not get into the file. Hidden are what Terraform marks as
sensitive, attributes with telling names such as password or token, start-up
scripts such as user_data, and copies of known secrets in other attributes. A
secret that nothing marks can remain: check a page before you publish it, or use
--redact strict, which shows no texts from the plan or the code at all but names,
sizes, places, address ranges, ports and versions. --show-sensitive turns all
hiding off; only you can read the file then, and the page says so.

` + factHelp + `

--findings adds the results of a security scanner from a SARIF file, or from the
JSON of Checkov or Trivy. --security runs one of the two on the plan, if it is
installed; it needs a source with a plan.

` + nameHelp + `
Nothing is printed to stdout; progress, notes and warnings go to stderr.`

const htmlExample = `  gocasso html --source ./infra --show
  gocasso html --source ./infra --state state.json --outfile docs/production
  gocasso html --source ./infra --security auto
  gocasso html --source ./infra --planfile plan.json --graphfile graph.dot --changes
  gocasso html --source tfdata.json --findings results.sarif
  gocasso html --source architecture.tvg.json --title "Overview"`

type htmlOptions struct {
	sourceFlags
	lookFlags
	factFlags
	security      string
	findings      []string
	showSensitive bool
	format        string
}

func newHTMLCommand(name string, open opener) *cobra.Command {
	var o htmlOptions
	cmd := &cobra.Command{
		Use:     name,
		Short:   "Write an interactive diagram as an HTML page",
		Long:    htmlLong,
		Example: htmlExample,
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return unlessPreviewed(runHTML(cmd.Context(), cmd, &o, open))
		},
	}
	o.sourceFlags.add(cmd)
	o.addAI(cmd)
	o.addDebug(cmd)
	f := cmd.Flags()
	o.factFlags.add(cmd)
	f.StringVar(&o.security, "security", "", "run this security `scanner` on the plan: auto, checkov, trivy")
	f.StringArrayVar(&o.findings, "findings", nil, "`file` with results of a security scanner (SARIF, or JSON of Checkov or Trivy); can be repeated")
	f.BoolVar(&o.showSensitive, "show-sensitive", false, "do not hide passwords, keys and scripts, and decode user_data")
	o.lookFlags.add(cmd)
	// TerraVision accepts it and warns.
	f.StringVar(&o.format, "format", "", "has no effect")
	if err := f.MarkHidden("format"); err != nil {
		panic(err) // only for a flag that does not exist
	}
	return cmd
}

func (o *htmlOptions) check(cmd *cobra.Command) error {
	if err := o.sourceFlags.check(cmd); err != nil {
		return err
	}
	if err := o.factFlags.check(); err != nil {
		return err
	}
	if o.showSensitive && o.redact == engine.RedactStrict {
		return &usageError{fmt.Errorf("--show-sensitive shows secrets, and --redact strict or %s hides all values; use one of the two", engine.RedactVariable)}
	}
	if o.security != "" {
		if err := engine.CheckSecurity(o.security); err != nil {
			return &usageError{err}
		}
	}
	if err := o.chooseDetail(&o.sourceFlags); err != nil {
		return err
	}
	return o.lookFlags.check(cmd, []string{"html"})
}

func runHTML(ctx context.Context, cmd *cobra.Command, o *htmlOptions, open opener) error {
	if err := o.check(cmd); err != nil {
		return err
	}
	if o.format != "" {
		(&console{w: cmd.ErrOrStderr()}).warn("--format has no effect here: the output is always HTML")
	}
	c, err := o.compile(ctx, cmd)
	if err != nil {
		return err
	}
	if err := o.view(c); err != nil {
		return err
	}
	if o.security != "" {
		c.out.debugf("running the scanner: %s", o.security)
	}
	page, err := o.page(ctx, c, engine.PageOptions{
		ShowSensitive: o.showSensitive, FindingsFiles: o.findings, Security: o.security,
	})
	if err != nil {
		return err
	}
	result, err := o.draw(ctx, c, o.origin(), engine.RenderOptions{Formats: []string{"html"}, Page: page})
	if err != nil {
		return err
	}
	file := o.file(c, "html")
	if err := writePage(file, result.Files["html"], o.showSensitive); err != nil {
		return fmt.Errorf("write page: %w", err)
	}
	dropAnnotations(c.out, file, filepath.Ext(file), o.annotate)
	if o.showSensitive {
		c.out.warn(file + " shows sensitive values; do not share it")
	}
	return o.finish(ctx, c, o.simplified, open, []string{file}, "")
}

// writePage writes the page. One with secrets is for this user only, also if it
// replaces a file that others can read.
func writePage(file string, data []byte, secret bool) error {
	if !secret {
		return os.WriteFile(file, data, 0o644) //nolint:gosec // a page without secrets is for sharing
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".gocasso-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}
