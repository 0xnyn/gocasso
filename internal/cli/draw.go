package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

const drawLong = `draw writes an architecture diagram of Terraform code, a plan or a graph file.

` + sourceHelp + `

One file is written for each format, and nothing to stdout.
` + nameHelp + `

An annotation file can add a title, labels on arrows, attributes such as address
ranges, and numbered flows; for Terraform also resources and arrows. A
terravision.yml or gocasso.yml in the source folder is used by itself.

` + factHelp + `
The html format shows all of these, with the details of each resource. Others
show one of changes, drift and costs, as signs on the resources: + created,
~ updated, - deleted, ± replaced, ≠ drifted, or an amount. --marks chooses.

--update brings a draw.io file up to date that gocasso wrote and you edited: what
you moved, restyled, relabelled or added stays, a title too. The file itself is
replaced, unless --outfile is given: then the result goes there, as do other
formats, and the file you edited is not touched. If nothing but the time in the
footer would change, the file keeps that time and is not rewritten.

A draw.io file remembers the flags that shaped it, and --update uses them again:
--title, --detail or --simplified, --use-tf-names, --use-resource-names,
--fontsize, --iconsize, --layout, --no-timestamp, --group-by, --annotate,
--compat, --correction, --redact, --changes, --drift with --state, --cost and --marks. A
flag that you give wins over the remembered one: --title "" goes back to no
title, and any of --changes, --drift and --cost replaces all three. Files are
remembered by their name in the working directory, and also looked for beside the
diagram; for one that was elsewhere, or is gone, give the flag again. --ignore-settings uses only the flags of the command.

--update refuses a file that seems to be the diagram of another project: if none
of the resources in it is in the new diagram, or fewer than one in ten and the
source has another name. Resources are compared by type and name, without module
and index. --update-force goes on all the same.

The footer has the time of drawing. Set SOURCE_DATE_EPOCH, in seconds since
1970, to get the same file from the same source every time, or leave the time
out with --no-timestamp.`

const drawExample = `  gocasso draw --source ./infra
  gocasso draw --source ./infra --varfile prod.tfvars --format png,svg --outfile docs/prod
  gocasso draw --source ./infra --mockcreds --simplified
  gocasso draw --source ./infra --planfile plan.json --graphfile graph.dot
  gocasso draw --source ./live --stack-plans ./plans --group-by unit
  gocasso draw --stack stack.yml
  gocasso draw --source ./infra --update docs/architecture.drawio
  gocasso draw --source architecture.tvg.json --annotate flows.yml --show`

type drawOptions struct {
	sourceFlags
	lookFlags
	factFlags
	formats []string
	scale   float64
	marks   string
	updateFlags
}

// updateFlags are for bringing a draw.io file up to date.
type updateFlags struct {
	update                      string
	updateExisting              bool
	keepRemoved, restoreDeleted bool
	force, ignoreSettings       bool

	found   map[string]string // set by reuse: the names that the file has for these paths
	current string            // set by writeUpdate: the file, if it was not rewritten
}

func newDrawCommand(open opener) *cobra.Command {
	var o drawOptions
	cmd := &cobra.Command{
		Use:     "draw",
		Short:   "Draw an architecture diagram",
		Long:    drawLong,
		Example: drawExample,
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return unlessPreviewed(runDraw(cmd.Context(), cmd, &o, open))
		},
	}
	o.sourceFlags.add(cmd)
	o.addAI(cmd)
	o.addDebug(cmd)
	f := cmd.Flags()
	f.StringSliceVar(&o.formats, "format", []string{"png"}, "output `formats`, separated by commas: "+strings.Join(engine.Formats(), ", ")+"; an extension of --outfile counts if this is not given")
	f.Float64Var(&o.scale, "scale", 0, "size of png, jpg, gif, bmp and tiff pictures, as a `factor` of the size at which SVG is shown (default 2)")
	f.StringVar(&o.marks, "marks", "", "`facts` that formats other than html show as signs on the resources: "+strings.Join(engine.MarkChoices(), ", ")+" (default the first of these that was asked for)")
	f.StringVar(&o.update, "update", "", "bring this draw.io `file` up to date and keep what was edited in it; with --outfile the result goes there instead")
	f.BoolVar(&o.updateExisting, "update-existing", false, "if the draw.io file to write is there already, bring it up to date as --update does; needs --outfile with an extension")
	f.BoolVar(&o.keepRemoved, "keep-removed", false, "with --update: keep what is gone from the code, faded")
	f.BoolVar(&o.restoreDeleted, "restore-deleted", false, "with --update: bring back what was deleted in draw.io")
	f.BoolVar(&o.force, "update-force", false, "with --update: go on although the file seems to be the diagram of another project")
	f.BoolVar(&o.ignoreSettings, "ignore-settings", false, "with --update: do not use the title and other flags that the file remembers")
	o.lookFlags.add(cmd)
	o.factFlags.add(cmd)
	return cmd
}

func runDraw(ctx context.Context, cmd *cobra.Command, o *drawOptions, open opener) error {
	for i, f := range o.formats {
		o.formats[i] = strings.ToLower(strings.TrimSpace(f))
	}
	if !cmd.Flags().Changed("format") {
		if o.update != "" {
			o.formats = []string{"drawio"}
		} else if named := o.namedFormat(); named != "" {
			o.formats = []string{named}
		}
	}
	update, err := o.prepareUpdate(cmd)
	if err != nil {
		return err
	}
	if err := o.sourceFlags.check(cmd); err != nil {
		return err
	}
	if err := o.lookFlags.check(cmd, o.formats); err != nil {
		return err
	}
	if err := o.factFlags.check(); err != nil {
		return err
	}
	if err := o.checkMarks(); err != nil {
		return err
	}
	if err := o.chooseDetail(&o.sourceFlags); err != nil {
		return err
	}
	if cmd.Flags().Changed("scale") && !(o.scale > 0) { // also NaN
		return &usageError{fmt.Errorf("--scale must be more than 0")}
	}
	c, err := o.compile(ctx, cmd)
	if err != nil {
		return err
	}
	if err := o.view(c); err != nil {
		return err
	}
	var page *engine.Page
	if o.any() {
		if page, err = o.page(ctx, c, engine.PageOptions{}); err != nil {
			return err
		}
		if o.state != "" && !slices.Contains(o.formats, "html") {
			c.out.warn("only the html format shows deployed values")
		}
	}
	update.Settings, update.Source = o.settings(c.workDir, c.report.Redact), engine.SourceID(o.origin(), c.workDir)
	result, err := o.draw(ctx, c, o.origin(), engine.RenderOptions{Formats: o.formats, Scale: o.scale, Page: page, Marks: o.marks, DrawIO: update})
	if other := (*engine.ForeignDrawIOError)(nil); errors.As(err, &other) {
		return &usageError{fmt.Errorf("%s was not updated, because %w. If it is the right file, use --update-force", o.update, other)}
	}
	if err != nil {
		return err
	}
	var files []string
	for _, format := range o.formats {
		if format == "drawio" && o.update != "" {
			continue
		}
		file := o.file(c, format)
		if slices.Contains(files, file) {
			continue
		}
		if err := os.WriteFile(file, result.Files[format], 0o644); err != nil { //nolint:gosec // a diagram is for sharing
			return fmt.Errorf("write diagram: %w", err)
		}
		files = append(files, file)
	}
	if o.update != "" {
		target := o.update
		if cmd.Flags().Changed("outfile") {
			target = o.file(c, "drawio")
		}
		if err := o.writeUpdate(c.out, result, target); err != nil {
			return err
		}
		files = append([]string{target}, files...)
	} else {
		dropAnnotations(c.out, files[0], filepath.Ext(files[0]), o.annotate)
	}
	return o.finish(ctx, c, o.simplified, open, files, o.current)
}

// checkMarks finds a choice of marks that nothing was asked for.
func (o *drawOptions) checkMarks() error {
	if err := engine.CheckMarks(o.marks); err != nil {
		return &usageError{err}
	}
	if asked, ok := map[string]bool{"changes": o.changes, "drift": o.drift, "cost": o.cost != ""}[o.marks]; ok && !asked {
		return &usageError{fmt.Errorf("--marks %s requires --%s", o.marks, o.marks)}
	}
	return nil
}

// writeUpdate writes the result to a file and says what may need a look. The
// file that was read is replaced in one go, because somebody's work is in it;
// if the result goes elsewhere, that file is not touched.
func (u *updateFlags) writeUpdate(out *console, result engine.Result, target string) error {
	r := result.DrawIO
	if !sameFile(target, u.update) {
		if err := os.WriteFile(target, result.Files["drawio"], 0o644); err != nil { //nolint:gosec // a diagram is for sharing
			return fmt.Errorf("write diagram: %w", err)
		}
	} else if r.Changed {
		if err := replaceFile(u.update, result.Files["drawio"]); err != nil {
			return fmt.Errorf("write diagram: %w", err)
		}
	} else {
		u.current = target
	}
	if !r.HadSnapshot {
		out.note(u.update + " does not say what was exported last time, so all places and styles in it are kept as if made by hand")
	}
	for _, list := range []struct {
		text string
		ids  []string
	}{
		{"deleted by hand and left out; --restore-deleted brings them back: ", r.Omitted},
		{"lines that draw.io routes anew, as their way no longer fits: ", r.Rerouted},
		{"lines of yours that lost an end: ", r.Detached},
	} {
		if len(list.ids) > 0 {
			out.note(list.text + strings.Join(list.ids, ", "))
		}
	}
	for _, pair := range r.Overlaps {
		out.note(pair[0] + " and " + pair[1] + " overlap")
	}
	out.debugf("update: changed %v, added %d, removed %d, moved %d, kept places %d", r.Changed, len(r.Added), len(r.Removed),
		len(r.Reparented), len(r.KeptGeometry))
	return nil
}

func sameFile(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// replaceFile gives a file, or the one that a link names, new content at once.
func replaceFile(name string, data []byte) error {
	name, err := filepath.EvalSymlinks(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".gocasso-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}
