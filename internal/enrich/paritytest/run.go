package paritytest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

// Status is the outcome of one case.
type Status string

// The outcomes. Only Pass is a success.
const (
	Pass           Status = "pass"
	Fail           Status = "fail"            // ran, with another result
	Error          Status = "error"           // returned an error or panicked
	NotImplemented Status = "not implemented" // did not run, or not for the case's provider
)

// Result is the outcome of running one or more steps on one case.
type Result struct {
	Case     string
	Provider string
	Status   Status
	// Diff holds the differences; for a Pass it may still have Order.
	Diff Diff
	// Err is set for Error and NotImplemented.
	Err error
	// Active is set if the reference changes anything in this case. A pass
	// without it only shows that the step leaves the case alone.
	Active bool
	// Notes says what was let through, and why.
	Notes []string
	// Warnings are what the steps reported.
	Warnings []enrich.Warning
}

// StrictOrder reports whether all orders agree too.
func (r Result) StrictOrder() bool { return r.Status == Pass && len(r.Diff.Order) == 0 }

// Report is the outcome of a run over the cases.
type Report struct {
	Title   string
	Results []Result
}

// Count returns how many cases passed, passed with strict order, and ran; of
// one provider, or of all for "".
func (r Report) Count(provider string) (passed, strict, total int) {
	for _, c := range r.Results {
		if provider != "" && c.Provider != provider {
			continue
		}
		total++
		if c.Status == Pass {
			passed++
		}
		if c.StrictOrder() {
			strict++
		}
	}
	return passed, strict, total
}

// Active returns in how many cases the reference changes anything.
func (r Report) Active() int {
	n := 0
	for _, c := range r.Results {
		if c.Active {
			n++
		}
	}
	return n
}

// Status is Pass only if every case passed. Else it is the first Fail or Error,
// or NotImplemented if there is none.
func (r Report) Status() Status {
	if len(r.Results) == 0 {
		return Error
	}
	for _, c := range r.Results {
		if c.Status != Pass && c.Status != NotImplemented {
			return c.Status
		}
	}
	if r.Pending() > 0 {
		return NotImplemented
	}
	return Pass
}

// Pending returns in how many cases a step did not run because it is not
// implemented, at all or for the provider. They are not passes.
func (r Report) Pending() int {
	n := 0
	for _, c := range r.Results {
		if c.Status == NotImplemented {
			n++
		}
	}
	return n
}

// Providers returns the providers of the cases, sorted.
func (r Report) Providers() []string {
	set := map[string]bool{}
	for _, c := range r.Results {
		set[c.Provider] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// Scoreboard is one line: cases passed in total and per provider.
func (r Report) Scoreboard() string {
	pending := r.Pending()
	if pending > 0 && pending == len(r.Results) {
		return fmt.Sprintf("%-44s not implemented", r.Title)
	}
	passed, strict, total := r.Count("")
	line := fmt.Sprintf("%-44s %2d/%d", r.Title, passed, total)
	for _, p := range r.Providers() {
		ok, _, n := r.Count(p)
		line += fmt.Sprintf("  %s %d/%d", p, ok, n)
	}
	line += fmt.Sprintf("  same order %d/%d, reference acts in %d", strict, total, r.Active())
	if pending > 0 {
		line += fmt.Sprintf(", PENDING %d", pending)
	}
	return line
}

// Option changes a run.
type Option func(*config)

type config struct {
	step  func(*Case) enrich.Step
	env   func(*enrich.State) (enrich.Env, error)
	cases func(*Case) bool
	after func(step int, st *enrich.State) // in RunPipeline; for tests of it
}

// WithStep runs step in place of the registered ones, for work in progress.
func WithStep(step enrich.Step) Option {
	return WithStepFor(func(*Case) enrich.Step { return step })
}

// WithStepFor is [WithStep] for a step that depends on the case.
func WithStepFor(step func(*Case) enrich.Step) Option {
	return func(c *config) { c.step = step }
}

// WithEnv replaces [RecordedEnv]. Its Warnings are recorded in any case.
func WithEnv(env func(*enrich.State) (enrich.Env, error)) Option {
	return func(c *config) { c.env = env }
}

// OnlyCases restricts a run to the cases with these names ("aws/bastion").
func OnlyCases(names ...string) Option {
	return func(c *config) { c.cases = func(k *Case) bool { return slices.Contains(names, k.Name) } }
}

// aliased lists where the reference's *replay* changes a key by accident: its
// loader copies only the outer dict, so original_graphdict shares its lists
// with the graph that step 3 edits. A live run copies both, and replaying with
// the oracle's --unalias option leaves the key alone. So for these the value
// from before the step is right as well.
func aliased(caseName string, step int, key string) bool {
	return caseName == "aws/sns-sqs-lambda" && step == 3 && key == "original_graphdict"
}

// Step returns the entry of [pipeline.Steps] with an upstream name.
func Step(name string) (enrich.StepInfo, error) {
	for _, s := range pipeline.Steps() {
		if s.Name == name {
			return s, nil
		}
	}
	return enrich.StepInfo{}, fmt.Errorf("no enrichment step %q", name)
}

// RunStep runs one step on every case, from the oracle's state before it, and
// compares with the oracle's state after it.
func RunStep(ctx context.Context, name string, opts ...Option) (Report, error) {
	s, err := Step(name)
	if err != nil {
		return Report{}, err
	}
	r, err := RunSteps(ctx, s.Number, s.Number, opts...)
	r.Title = fmt.Sprintf("%02d %s", s.Number, s.Name)
	return r, err
}

// RunSteps runs steps from to to, one after the other, on every case, from the
// oracle's state before the first. The result is compared with the oracle's
// state after the last, and if that is [LastStep] so is the exported graph.
func RunSteps(ctx context.Context, from, to int, opts ...Option) (Report, error) {
	if from < 1 || to > LastStep || from > to {
		return Report{}, fmt.Errorf("bad step range %d to %d", from, to)
	}
	cfg, cases, err := prepare(opts)
	if err != nil {
		return Report{}, err
	}
	report := Report{Title: fmt.Sprintf("steps %02d to %02d", from, to), Results: make([]Result, len(cases))}
	each(cases, func(i int, c *Case) { report.Results[i] = runCase(ctx, c, from, to, cfg) })
	return report, nil
}

func prepare(opts []Option) (config, []*Case, error) {
	cfg := config{env: RecordedEnv}
	for _, o := range opts {
		o(&cfg)
	}
	cases, err := Cases()
	if err != nil {
		return cfg, nil, err
	}
	if cfg.cases != nil {
		cases = slices.DeleteFunc(cases, func(c *Case) bool { return !cfg.cases(c) })
	}
	if len(cases) == 0 {
		return cfg, nil, errors.New("no golden case selected")
	}
	return cfg, cases, nil
}

// each calls f for every case, several at a time.
func each(cases []*Case, f func(i int, c *Case)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, c := range cases {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f(i, c)
		})
	}
	wg.Wait()
}

// RecordedEnv is [enrich.NewEnv] with the options the goldens were recorded
// with: tools/oracle/oracle.py replays with debug set, in an empty working
// directory and without any TV_ variable. No case depends on a TF_VAR_ one.
//
// The empty directory is one that does not exist, so that no file of this
// machine can take part.
func RecordedEnv(st *enrich.State) (enrich.Env, error) {
	env, err := enrich.NewEnv(st)
	env.Options.Debug = true
	env.Options.Replay = true
	env.Options.WorkDir = "/nonexistent/gocasso-replay"
	return env, err
}

func runCase(ctx context.Context, c *Case, from, to int, cfg config) (r Result) {
	r = Result{Case: c.Name, Provider: c.Provider}
	fail := func(err error) Result {
		r.fail(err)
		return r
	}
	// One crashing case must not hide the results of the others.
	defer func() {
		if p := recover(); p != nil {
			r.fail(panicError(p))
		}
	}()

	steps := slices.Clone(pipeline.Steps()[from-1 : to])
	if cfg.step != nil {
		run := cfg.step(c)
		for i := range steps {
			steps[i].Run = run
		}
	}
	for _, s := range steps { // before the work of loading the case
		if s.Run == nil {
			return fail(s.Apply(ctx, nil, enrich.Env{}))
		}
	}
	st, err := c.State(from - 1)
	if err != nil {
		return fail(err)
	}
	env, err := cfg.env(st)
	if err != nil {
		return fail(err)
	}
	env.Warnings = func(w enrich.Warning) { r.Warnings = append(r.Warnings, w) }
	for _, s := range steps {
		if err := s.Apply(ctx, st, env); err != nil {
			return fail(err)
		}
	}
	if err := r.compare(c, st, from, to); err != nil {
		return fail(err)
	}
	r.Status = Pass
	if !r.Diff.Equal() {
		r.Status = Fail
	}
	return r
}

func (r *Result) fail(err error) {
	r.Status, r.Err = Error, err
	if errors.Is(err, enrich.ErrNotImplemented) {
		r.Status = NotImplemented
	}
}

func panicError(p any) error { return fmt.Errorf("panic: %v\n%s", p, debug.Stack()) }

func (r *Result) compare(c *Case, st *enrich.State, from, to int) error {
	before, err := c.snapshot(from - 1)
	if err != nil {
		return err
	}
	after, err := c.snapshot(to)
	if err != nil {
		return err
	}
	got, want := st.Dict(), after.state
	for step := from; step <= to; step++ {
		for key := range before.state.All() {
			if !aliased(c.Name, step, key) {
				continue
			}
			var unchanged Diff
			unchanged.graph(key, got.Get(key), before.state.Get(key))
			if unchanged.Equal() {
				want = copyWith(want, key, got.Get(key))
				r.Notes = append(r.Notes, key+" unchanged; the reference changes it only in a replay")
			}
		}
	}
	r.Diff = compareStates(got, want)
	changed, err := c.changedIn(from, to)
	if err != nil {
		return err
	}
	r.Active = len(changed) > 0
	r.markUntouched(changed)
	if to == LastStep {
		export, err := c.CheckExport(st)
		if err != nil {
			return err
		}
		r.Diff.Content = append(r.Diff.Content, export.Content...)
	}
	return nil
}

// copyWith returns a shallow copy of d with one key set.
func copyWith(d *graph.Dict, key string, v graph.Value) *graph.Dict {
	c := &graph.Dict{}
	for k, x := range d.All() {
		c.Set(k, x)
	}
	c.Set(key, v)
	return c
}

// changedIn returns the keys that the reference changed in a range of steps.
func (c *Case) changedIn(from, to int) (map[string]bool, error) {
	changed := map[string]bool{}
	for step := from; step <= to; step++ {
		s, err := c.snapshot(step)
		if err != nil {
			return nil, err
		}
		maps.Copy(changed, s.changed)
	}
	return changed, nil
}

// markUntouched points out differences in keys that the reference did not
// change at all, which usually mean that a shared value was modified.
func (r *Result) markUntouched(changed map[string]bool) {
	for i, line := range r.Diff.Content {
		key, rest, _ := strings.Cut(line, ":")
		if !changed[key] {
			r.Diff.Content[i] = key + " (left alone by the reference):" + rest
		}
	}
}

// RunStepParity tests one step, by its upstream name, on every golden case. A
// step that is not implemented fails the test.
func RunStepParity(t *testing.T, name string, opts ...Option) {
	t.Helper()
	r, err := RunStep(t.Context(), name, opts...)
	if err != nil {
		t.Fatal(err)
	}
	r.Check(t)
}

// RunPipelineParity tests consecutive steps, by their upstream names, on every
// golden case; see [RunSteps].
func RunPipelineParity(t *testing.T, first, last string, opts ...Option) {
	t.Helper()
	from, err := Step(first)
	if err != nil {
		t.Fatal(err)
	}
	to, err := Step(last)
	if err != nil {
		t.Fatal(err)
	}
	r, err := RunSteps(t.Context(), from.Number, to.Number, opts...)
	if err != nil {
		t.Fatal(err)
	}
	r.Check(t)
}

// Check makes each case a subtest, which fails with its differences, and logs
// the scoreboard. A step that is implemented for no case fails the test; where
// it only lacks the case's provider, the case is skipped.
func (r Report) Check(t *testing.T) {
	t.Helper()
	t.Log(r.Scoreboard())
	if n := r.Pending(); n > 0 && n == len(r.Results) {
		t.Fatalf("%s: not implemented; add it to pipeline.Steps", r.Title)
	}
	for _, c := range r.Results {
		t.Run(c.Case, func(t *testing.T) {
			for _, note := range c.Notes {
				t.Log(note)
			}
			switch c.Status {
			case Pass:
			case NotImplemented:
				t.Skip("PENDING, not a pass: " + c.Explain())
			case Fail, Error:
				t.Error(c.Explain())
			}
		})
	}
}

// Explain says in a few lines what went wrong, or that nothing did.
func (r Result) Explain() string {
	switch r.Status {
	case Pass:
		return r.Case + ": pass"
	case Error, NotImplemented:
		text := fmt.Sprintf("%s: %v", r.Case, r.Err)
		var crash *enrich.PanicError
		if errors.As(r.Err, &crash) {
			text += "\n" + string(crash.Stack)
		}
		return text
	case Fail:
	}
	return fmt.Sprintf("%s: %d differences\n%s", r.Case, len(r.Diff.Content), r.Diff)
}
