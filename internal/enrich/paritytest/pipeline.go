package paritytest

import (
	"context"
	"fmt"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
)

// PipelineReport is the outcome of running all steps in a row on every case,
// from the input the case was recorded from. The state is compared after every
// step, and never replaced by the oracle's: a mistake in one step shows in it
// and in those after it.
type PipelineReport struct {
	// Loaded compares the state before the first step.
	Loaded Report
	// Steps has the state after each step, one report a step.
	Steps []Report
	// Export compares the exported graph with oracle-final.json byte for byte
	// and with expected.json in content.
	Export Report
	// Recaptured compares the exports of the cases whose recorded base graph is
	// stale, run from base.recaptured.json, with expected.recaptured.json, byte
	// for byte.
	Recaptured Report
}

// Reports returns all parts in order.
func (p PipelineReport) Reports() []Report {
	all := append([]Report{p.Loaded}, p.Steps...)
	return append(all, p.Export, p.Recaptured)
}

// FirstDivergence names the first part in which a case did not pass, or "".
func (p PipelineReport) FirstDivergence(caseName string) string {
	for _, r := range p.Reports() {
		for _, c := range r.Results {
			if c.Case == caseName && c.Status != Pass {
				return r.Title
			}
		}
	}
	return ""
}

// RunPipeline runs all registered steps on every case; see [PipelineReport].
func RunPipeline(ctx context.Context, opts ...Option) (PipelineReport, error) {
	cfg, cases, err := prepare(opts)
	if err != nil {
		return PipelineReport{}, err
	}
	report := func(title string, cases int) Report { return Report{Title: title, Results: make([]Result, cases)} }
	p := PipelineReport{
		Loaded: report("pipeline 00 loaded", len(cases)),
		Export: report("pipeline export", len(cases)),
	}
	for _, s := range pipeline.Steps() {
		p.Steps = append(p.Steps, report(fmt.Sprintf("pipeline %02d %s", s.Number, s.Name), len(cases)))
	}
	each(cases, func(i int, c *Case) {
		results := runPipeline(ctx, c, cfg)
		p.Loaded.Results[i] = results[0]
		for n := range p.Steps {
			p.Steps[n].Results[i] = results[n+1]
		}
		p.Export.Results[i] = results[LastStep+1]
	})

	var stale []*Case
	for _, c := range cases {
		if c.Stale() {
			stale = append(stale, c)
		}
	}
	p.Recaptured = report("recaptured export", len(stale))
	each(stale, func(i int, c *Case) { p.Recaptured.Results[i] = runRecaptured(ctx, c, cfg) })
	return p, nil
}

// runPipeline returns the results before the first step, after each step, and
// of the export. After an error the remaining ones have the same error.
func runPipeline(ctx context.Context, c *Case, cfg config) (results []Result) {
	results = make([]Result, LastStep+2)
	for i := range results {
		results[i] = Result{Case: c.Name, Provider: c.Provider}
	}
	at := 0
	failRest := func(err error) {
		for i := at; i < len(results); i++ {
			results[i].fail(err)
		}
	}
	defer func() {
		if p := recover(); p != nil {
			failRest(panicError(p))
		}
	}()

	st, env, err := c.start(cfg, false)
	if err != nil {
		failRest(err)
		return results
	}
	env.Warnings = func(w enrich.Warning) { results[at].Warnings = append(results[at].Warnings, w) }
	for _, s := range pipeline.Steps() {
		if err := results[at].compareSnapshot(c, st, at); err != nil {
			failRest(err)
			return results
		}
		at++
		if err := s.Apply(ctx, st, env); err != nil {
			failRest(err)
			return results
		}
		if cfg.after != nil {
			cfg.after(at, st)
		}
	}
	if err := results[at].compareSnapshot(c, st, at); err != nil {
		failRest(err)
		return results
	}
	at++
	d, err := c.CheckExport(st)
	if err != nil {
		failRest(err)
		return results
	}
	results[at].Active = true
	results[at].set(d)
	return results
}

// start returns the input of a case and the environment to run it in.
func (c *Case) start(cfg config, recaptured bool) (*enrich.State, enrich.Env, error) {
	st, err := c.Input(recaptured)
	if err != nil {
		return nil, enrich.Env{}, err
	}
	env, err := cfg.env(st)
	return st, env, err
}

// compareSnapshot compares with the oracle's state after a step, strictly:
// nothing is let through, since the sharing of the reference's loader is there.
func (r *Result) compareSnapshot(c *Case, st *enrich.State, step int) error {
	s, err := c.snapshot(step)
	if err != nil {
		return err
	}
	r.Active = len(s.changed) > 0
	r.set(compareStates(st.Dict(), s.state))
	return nil
}

func (r *Result) set(d Diff) {
	r.Diff, r.Status = d, Pass
	if !d.Equal() {
		r.Status = Fail
	}
}

func runRecaptured(ctx context.Context, c *Case, cfg config) (r Result) {
	r = Result{Case: c.Name, Provider: c.Provider, Active: true}
	defer func() {
		if p := recover(); p != nil {
			r.fail(panicError(p))
		}
	}()
	st, env, err := c.start(cfg, true)
	if err != nil {
		r.fail(err)
		return r
	}
	if err := pipeline.Run(ctx, st, env); err != nil {
		r.fail(err)
		return r
	}
	d, err := c.checkExport(st, "expected.recaptured.json")
	if err != nil {
		r.fail(err)
		return r
	}
	r.set(d)
	return r
}

// Check makes each part a subtest with its cases below it. For a case that
// fails, only the first part that differs says how; the others follow from it.
func (p PipelineReport) Check(t *testing.T) {
	t.Helper()
	first := map[string]string{}
	for _, r := range p.Reports() {
		for i, c := range r.Results {
			if c.Status != Fail || r.Title == p.Recaptured.Title {
				continue
			}
			if first[c.Case] == "" {
				first[c.Case] = r.Title
				continue
			}
			r.Results[i].Diff = Diff{Content: []string{"follows from: " + first[c.Case]}}
		}
		t.Run(r.Title, r.Check)
	}
}
