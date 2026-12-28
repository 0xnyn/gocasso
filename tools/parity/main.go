// Command parity runs the ported enrichment steps on the golden cases and
// prints how many match the oracle.
//
//	go run ./tools/parity                          # every step alone, then all in a row
//	go run ./tools/parity -v -step add_relations   # one step, with differences
//	go run ./tools/parity -from 3 -to 18           # steps in a row, then the export
//	go run ./tools/parity -doc project/parity.md   # also refresh its tables
//
// It also writes the result as JSON, for PROGRESS.md and for scripts. The exit
// code is 1 if a step differs. A step that is not ported, for the provider of a
// case or at all, does not fail the run, but is listed as pending.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

var errDiffers = errors.New("a ported step differs from the reference")

type config struct {
	step     string
	from, to int
	verbose  bool
	out, doc string
}

func main() {
	var c config
	flag.StringVar(&c.step, "step", "", "run only the step with this upstream `name`")
	flag.IntVar(&c.from, "from", 0, "with -to: run steps in a row, starting with this `number`")
	flag.IntVar(&c.to, "to", 0, "with -from: the last step's `number`")
	flag.BoolVar(&c.verbose, "v", false, "print the differences of each failing case")
	flag.StringVar(&c.out, "json", filepath.Join(".tools", "parity.json"), "write the summary to this `file`; empty for none")
	flag.StringVar(&c.doc, "doc", "", "replace the generated tables in this Markdown `file`; needs a full run")
	flag.Parse()

	if err := run(context.Background(), os.Stdout, c); err != nil {
		fmt.Fprintln(os.Stderr, "parity:", err)
		os.Exit(1)
	}
}

// results are the reports of a run. A full run has both parts, others only
// steps.
type results struct {
	steps    []paritytest.Report
	pipeline *paritytest.PipelineReport
}

func (r results) all() []paritytest.Report {
	if r.pipeline == nil {
		return r.steps
	}
	return append(append([]paritytest.Report{}, r.steps...), r.pipeline.Reports()...)
}

func run(ctx context.Context, w io.Writer, c config) error {
	if c.doc != "" && (c.step != "" || c.from != 0 || c.to != 0) {
		return errors.New("-doc needs a full run, without -step, -from and -to")
	}
	found, err := collect(ctx, c)
	if err != nil {
		return err
	}
	cases, err := paritytest.Cases()
	if err != nil {
		return err
	}
	summary, rows := &graph.Dict{}, graph.NewList()
	summary.Set("cases", graph.Int(len(cases)))
	summary.Set("runs", rows)
	differs := false
	for i, r := range found.all() {
		if i == len(found.steps) {
			fmt.Fprintln(w, "\nAll steps in a row, from each case's input:")
		}
		fmt.Fprintln(w, r.Scoreboard())
		for _, k := range r.Results {
			if c.verbose && (k.Status == paritytest.Fail || k.Status == paritytest.Error) {
				fmt.Fprintln(w, "  "+k.Explain())
			}
		}
		switch r.Status() {
		case paritytest.Fail, paritytest.Error:
			differs = true
		case paritytest.Pass, paritytest.NotImplemented:
		}
		rows.Append(describe(r))
	}
	if c.out != "" {
		if err := os.MkdirAll(filepath.Dir(c.out), 0o750); err != nil {
			return err
		}
		data := append(graph.EncodeJSON(summary, graph.JSONFormat{Indent: 2, Unicode: true}), '\n')
		if err := os.WriteFile(c.out, data, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(w, "\nsummary written to %s\n", c.out)
	}
	if c.doc != "" {
		if err := updateDoc(c.doc, found); err != nil {
			return err
		}
		fmt.Fprintf(w, "tables written to %s\n", c.doc)
	}
	if differs {
		return errDiffers
	}
	return nil
}

func collect(ctx context.Context, c config) (results, error) {
	switch {
	case c.from != 0 || c.to != 0:
		r, err := paritytest.RunSteps(ctx, c.from, c.to)
		return results{steps: []paritytest.Report{r}}, err
	case c.step != "":
		r, err := paritytest.RunStep(ctx, c.step)
		return results{steps: []paritytest.Report{r}}, err
	}
	var found results
	for _, s := range pipeline.Steps() {
		r, err := paritytest.RunStep(ctx, s.Name)
		if err != nil {
			return found, err
		}
		found.steps = append(found.steps, r)
	}
	p, err := paritytest.RunPipeline(ctx)
	found.pipeline = &p
	return found, err
}

func describe(r paritytest.Report) graph.Value {
	d := &graph.Dict{}
	d.Set("title", graph.Str(r.Title))
	d.Set("status", graph.Str(r.Status()))
	count := func(provider string) *graph.Dict {
		passed, strict, total := r.Count(provider)
		n := &graph.Dict{}
		n.Set("passed", graph.Int(passed))
		n.Set("same_order", graph.Int(strict))
		n.Set("total", graph.Int(total))
		return n
	}
	d.Set("all", count(""))
	providers := &graph.Dict{}
	for _, p := range r.Providers() {
		providers.Set(p, count(p))
	}
	d.Set("providers", providers)
	d.Set("pending", graph.Int(r.Pending()))
	d.Set("reference_acts_in", graph.Int(r.Active()))
	failures := graph.NewList()
	for _, c := range r.Results {
		if c.Status == paritytest.Pass {
			continue
		}
		f := &graph.Dict{}
		f.Set("case", graph.Str(c.Case))
		f.Set("status", graph.Str(c.Status))
		if c.Err != nil {
			f.Set("error", graph.Str(c.Err.Error()))
		}
		f.Set("differences", graph.NewStrList(c.Diff.Content...))
		failures.Append(f)
	}
	d.Set("failures", failures)
	return d
}
