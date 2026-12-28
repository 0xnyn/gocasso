package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/explain"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/rules"
)

// Input names what to make a diagram of.
type Input struct {
	// Source is a path that ends in .json, in any case: a graph file
	// (.tvg.json) or a tfdata.json, the file that the reference's --debug
	// writes. The content decides which. Anything else is a folder with Terraform
	// or Terragrunt code, or the URL of a repository with Terraform code.
	Source string
	// PlanFile and GraphFile are Terraform's plan as JSON and its graph as DOT
	// (--planfile, --graphfile), of the code in Source. No engine runs then.
	PlanFile, GraphFile string
	// Stack is a folder of Terragrunt units, or a manifest that lists root modules
	// (--stack); it takes the place of Source. StackPlans is a folder with a plan
	// for each unit, so that no engine runs (--stack-plans), and StackMap a file
	// with more wires between units (--stack-map); with one of them, Source can name
	// the folder of units as well. See docs/guide/inputs/stacks.md.
	Stack, StackPlans, StackMap string
}

// Options are the choices for [Compile]. Start from [DefaultOptions].
type Options struct {
	// Annotations is the path of an annotation file, or "" (--annotate).
	Annotations string
	// Simplified leaves out networks and other detail (--simplified).
	Simplified bool
	// GroupBy is [GroupByUnit] for a box for each unit of a stack (--group-by), or
	// "".
	GroupBy string
	// Steps are for the enrichment steps. Compile sets Replay itself. Whoever
	// owns the process fills in WorkDir, Agentcore and TFVars. Its Corrections are
	// for the base graph and for annotations of a graph file too; the zero value
	// gives exactly TerraVision's result. See [CorrectionsFrom].
	Steps enrich.Options
	// Limits are for the size of every input, see [ReadLimits]. That for nodes is
	// Steps.MaxNodes, which the steps need too.
	Limits graph.Limits
	// Ingest is for Terraform code and plan files.
	Ingest IngestOptions
	// AI is for suggestions by a language model. The zero value asks none, and
	// uses those that an earlier run saved.
	AI AIOptions
	// Explain records where each node and link comes from, for [Explain].
	Explain bool
	// Timeout limits the engine's commands together, and then the enrichment
	// steps together; 0 is no limit. See [LimitsFrom].
	Timeout time.Duration
	// DebugDir is where Compile writes a tfdata.json, for Terraform code and plan
	// files (--debug). Secrets in it are hidden, as far as the plan or their names
	// tell them. "" is nowhere.
	DebugDir string
	// Redact is how much is hidden in all outputs: [RedactStandard], [RedactStrict], or
	// "" for what the gocasso.yml of the source says, and else the standard
	// (--redact). See [RedactFrom].
	Redact string
	// DebugUnredacted leaves the secrets in that file in clear, as TerraVision
	// does. Only for a user who asks for it, whatever the corrections.
	DebugUnredacted bool
}

// DefaultOptions returns the reference's defaults, with the corrections of its
// mistakes that apply by default.
func DefaultOptions() Options {
	steps := enrich.DefaultOptions(rules.Common())
	steps.Corrections = enrich.DefaultCorrections().With(exactWires)
	return Options{Steps: steps, Limits: graph.DefaultLimits()}
}

func (o Options) limits() graph.Limits {
	l := o.Limits
	l.Nodes = o.Steps.MaxNodes
	return l
}

// Kind says what an [Input] turned out to be.
type Kind string

// The kinds of input.
const (
	KindGraph     Kind = "graph file"
	KindReplay    Kind = "tfdata.json"
	KindPlan      Kind = "plan file"
	KindTerraform Kind = "Terraform source"
	KindStack     Kind = "stack"
)

// Report says what happened in [Compile], besides the result. It is filled in
// as far as possible if there is an error.
type Report struct {
	Kind Kind
	// Warnings are in the order they arose. Step is the upstream name of the
	// enrichment step, or "" outside the steps.
	Warnings []enrich.Warning
	// Engine is the engine that ran, such as "Terraform 1.17.3", or "".
	Engine string
	// MockCreds is set if the plan was made with placeholder credentials, so that
	// nothing in it comes from the cloud.
	MockCreds bool
	// DebugFile is the tfdata.json that was written, or "".
	DebugFile string
	// AIPreview is the request that would be sent to the language model, if
	// Options.AI.Preview is set. The graph is then without suggestions.
	AIPreview string
	// Redact is the mode that was in force, RedactStandard or RedactStrict.
	Redact string
	// Corrections says which corrections were on, and which made a difference.
	Corrections CorrectionReport

	// Units says which unit the nodes of a stack are from, and what of the links
	// between units is not in the graph; pass it to [Render]. It is nil for
	// anything else.
	Units *Units

	strict  *overlay.Strict // in strict mode, and with Options.Explain
	chains  []chain         // with Options.Explain, the links between units
	history *explain.Report // with Options.Explain
	env     enrich.Env      // that history was recorded with
	// With Options.Explain, the finished graph, and what it would be without each
	// correction that made a difference.
	graph   *graph.Graph
	labels  map[string]string
	without []counterfactual
}

func (r *Report) warn(message string) {
	r.Warnings = append(r.Warnings, enrich.Warning{Message: message})
}

// warningKind is a kind of warning of which some projects have dozens, that all
// mean the same for the diagram.
type warningKind struct {
	// match has the text of a warning, after the unit of a stack; its first group
	// is what the example names.
	match *regexp.Regexp
	// one and many are what is counted, and rest is the end of the sentence.
	one, many, rest string
	// always is set if a single one is said like this, too.
	always bool
}

func warningKinds() []warningKind {
	const lost = " A link or label that depends on one may be missing; --debug lists them all."
	return []warningKind{
		{
			regexp.MustCompile(`^Cannot fully resolve ([^ ,]+),`), "attribute value", "attribute values",
			" could not be worked out from the code, such as %s." + lost, true,
		},
		{
			regexp.MustCompile(`^Cannot resolve (.+, assigning empty value in module .+)$`), "expression", "expressions",
			" in calls of modules could not be worked out from the code, such as %s." + lost, true,
		},
		{
			regexp.MustCompile(`^(\S.* uses one entry of .+), and which one cannot be told; it is not linked to any$`), "link", "links",
			" could not be drawn, because the code picks one entry of a list or map and which one cannot be told: for example, %s. " +
				"To draw one, add it to connect in an annotation file; --debug lists them all.", false,
		},
		{
			regexp.MustCompile(`^ambiguous for_each reference, connection omitted: (.+)$`), "link", "links",
			" could not be drawn, because it cannot be told which instance of a for_each is meant, such as %s. --debug lists them all.", false,
		},
		{
			regexp.MustCompile(`^(\S+) connects one of several sources with one of several functions, and which cannot be told; it is not drawn$`),
			"event source mapping", "event source mappings",
			" could not be drawn, because it cannot be told which source and function are meant, such as %s. --debug lists them all.", false,
		},
	}
}

// unitPrefix is how the warnings of a stack start.
var unitPrefix = regexp.MustCompile(`^[^ ]+: `)

// Messages returns the warnings as texts. Unless all are asked for, those of one
// [warningKind] are one line together, with a count and an example, after those
// that are about one thing each.
func (r Report) Messages(all bool) []string {
	kinds := warningKinds()
	found := make([][]string, len(kinds)) // the examples
	first := make([]string, len(kinds))   // the first text as it was
	var messages, coarse []string
next:
	for _, w := range r.Warnings {
		if all {
			messages = append(messages, w.Message)
			continue
		}
		if link, is := strings.CutPrefix(w.Message, lessExact); is {
			coarse = append(coarse, link)
			continue
		}
		unit := unitPrefix.FindString(w.Message)
		for i, k := range kinds {
			for _, prefix := range []string{"", unit} {
				if m := k.match.FindStringSubmatch(w.Message[len(prefix):]); m != nil {
					example := prefix + strings.Replace(m[1], ", assigning empty value in module ", " in module ", 1)
					if len(found[i]) == 0 {
						first[i] = w.Message
					}
					found[i] = append(found[i], example)
					continue next
				}
			}
		}
		messages = append(messages, w.Message)
	}
	if len(coarse) > 0 {
		const shown = 3
		text := strings.Join(coarse[:min(shown, len(coarse))], "; ")
		if n := len(coarse) - shown; n > 0 {
			text += fmt.Sprintf("; and %d more, which --debug lists", n)
		}
		messages = append(messages, count(len(coarse), "connection")+" between units could not be followed to a resource at each end: "+text)
	}
	for i, k := range kinds {
		switch n := len(found[i]); {
		case n == 0:
		case n == 1 && !k.always:
			messages = append(messages, first[i])
		default:
			counted := k.many
			if n == 1 {
				counted = k.one
			}
			messages = append(messages, fmt.Sprintf("%d %s"+k.rest, n, counted, found[i][0]))
		}
	}
	return messages
}

// Compile makes the finished graph of an input, ready for [Render]: all of
// compile_tfdata of the reference.
//
// Terraform code is planned with the engine that Options.Ingest names, in a copy
// of the folder; plan files are read as they are. Then the source is parsed and
// all enrichment steps run.
//
// Several root modules, see Input.Stack, are planned apart and joined by package
// stack. A folder with several Terragrunt units is treated like that, too, unless
// the correction of KW-74 is off.
//
// A graph file is taken as written; see [LoadGraph]. A tfdata.json is replayed:
// all enrichment steps run again, on the recorded base graph and attributes;
// see [enrich.FromReplay] for what the reference's replay does differently from
// a fresh run. What it leaves out, so does this: saved AI suggestions are not
// applied, and variable files whose values an older dump lacks are not read.
//
// At the end come the suggestions of a language model, see [AIOptions], and
// --simplified.
//
// Cancelling ctx stops everything, the engine's processes included. Whoever owns
// the process should cancel it on an interrupt.
func Compile(ctx context.Context, in Input, opt Options) (*enrich.State, Report, error) {
	report := Report{Redact: RedactStandard}
	if err := opt.checkRedact(); err != nil {
		return nil, report, err
	}
	if opt.Redact == RedactStrict {
		report.Redact = RedactStrict
	}
	ai, err := newAdvisor(ctx, opt, &report)
	if err != nil {
		return nil, report, err
	}
	switch {
	case asksForStack(in, opt):
		report.Kind = KindStack
	case in.PlanFile != "" || in.GraphFile != "":
		report.Kind = KindPlan
	case !strings.HasSuffix(strings.ToLower(in.Source), ".json"):
		report.Kind = KindTerraform
	}
	if report.Kind != "" {
		st, err := compileCode(ctx, in, opt, ai, &report)
		if err != nil {
			return nil, report, err
		}
		report.finish(st)
		return report.veiled(st, opt), report, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, report, err
	}
	report.Kind = KindGraph
	st, err := LoadGraph(in.Source, GraphOptions{
		Annotations: opt.Annotations, Corrections: opt.Steps.Corrections, Warn: report.warn, Limits: opt.limits(),
	})
	if err == nil && opt.Explain {
		if report.env, err = environment(st); err == nil {
			report.history = explain.Static(st, report.env)
		}
	}
	if errors.Is(err, graph.ErrDebugDump) {
		report.Kind = KindReplay
		st, err = replay(ctx, in.Source, opt, &report)
	}
	if err != nil {
		return nil, report, err
	}
	if report.strict == nil {
		if err := report.learnNames(st, opt); err != nil {
			return nil, report, err
		}
	}
	// The project's README is elsewhere, and what an earlier run saved belongs to
	// Terraform code.
	if err := finish(ctx, st, opt, ai, "", nil); err != nil {
		return nil, report, fmt.Errorf("%s: %w", in.Source, err)
	}
	report.finish(st)
	return report.veiled(st, opt), report, nil
}

// finish records what is only known at the end.
func (r *Report) finish(st *enrich.State) {
	r.Corrections, r.graph, r.labels = correctionReport(st), st.Graph, labelsOf(st)
}

// finish does what comes after enrichment, for every kind of input.
func finish(ctx context.Context, st *enrich.State, opt Options, ai *advisor, sourceDir string, savedIn []string) error {
	if err := ai.advise(ctx, st, sourceDir, savedIn); err != nil {
		return err
	}
	observe := func(change string) {
		if ai.report.history != nil {
			ai.report.history.Observe(change, st, ai.report.env)
		}
	}
	observe("AI suggestions")
	if !opt.Simplified {
		return nil
	}
	if ai.report.history == nil {
		return Simplify(st)
	}
	before := st.Clone()
	if err := Simplify(st); err != nil {
		return err
	}
	observe(explain.StepSimplify)
	runs, err := withoutInView(ctx, before, st, opt.Steps.Corrections)
	ai.report.without = append(ai.report.without, runs...)
	slices.SortStableFunc(ai.report.without, func(a, b counterfactual) int { return cmp.Compare(a.id, b.id) })
	return err
}

// readError says what was being done when a file could not be read; one that is
// too large says so itself.
func readError(doing string, err error) error {
	if over := (*graph.LimitError)(nil); errors.As(err, &over) {
		return err
	}
	return fmt.Errorf("%s: %w", doing, err)
}

func replay(ctx context.Context, path string, opt Options, report *Report) (*enrich.State, error) {
	data, err := opt.limits().ReadFile(path)
	if err != nil {
		return nil, readError("read tfdata.json", err)
	}
	v, err := graph.DecodeJSON(graph.UTF8(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	dump, ok := v.(*graph.Dict)
	if !ok {
		return nil, fmt.Errorf("%s: not a JSON object", path)
	}
	st, done, err := resume(dump)
	if err == nil && st == nil {
		st, err = enrich.FromReplay(dump)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := opt.limits().Check(st.Graph); err != nil {
		return nil, graph.Named(path, err)
	}
	st.UseCorrections(opt.Steps.Corrections) // KW-75 is about the provider
	if err := st.DetectProvider(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if opt.Annotations != "" {
		// Upstream quirk: the option is ignored for a tfdata.json, silently; it
		// has the annotations of the recorded run.
		report.warn("a tfdata.json is replayed with the annotations it was recorded with; ignored " + opt.Annotations)
	}
	if err := report.learnNames(st, opt); err != nil {
		return nil, err
	}
	opt.Steps.Replay = true
	if err := enrichState(ctx, st, opt, report, done); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// runFrom is pipeline.Run for a state on which the first steps ran already.
func runFrom(ctx context.Context, st *enrich.State, env enrich.Env, done int) error {
	for _, step := range pipeline.Steps()[done:] {
		if err := step.Apply(ctx, st, env); err != nil {
			return err
		}
	}
	return nil
}

// noAttributes starts TerraVision's warning about a node of the plan that has none.
const noAttributes = "Key is not in container:"

// withoutAttributes says the same in a way that helps.
func withoutAttributes(st *enrich.State, node string) string {
	address := overlay.Address(node)
	for _, c := range overlay.ReadPlan(st, overlay.NewRedactor(st, false)).Changes {
		if overlay.Address(c.Address) == address && (c.Action == overlay.Delete || c.Action == overlay.Forget) {
			return fmt.Sprintf("%s is drawn without its attributes, because the plan is going to %s it and has none for it afterwards; "+
				"nothing needs to be done", address, c.Action)
		}
	}
	return fmt.Sprintf("%s is drawn without its attributes, because the plan has none for it; links and labels that need them can be missing. "+
		"If the plan is a file, make it anew from the code in %s", address, graph.PyStr(st.CodePath))
}

// enrichState runs the steps on a state, except for those that are done already,
// under the time limit.
func enrichState(ctx context.Context, st *enrich.State, opt Options, report *Report, done int) error {
	env, err := enrich.NewEnv(st)
	if err != nil {
		return err
	}
	env.Options = opt.Steps
	env.Warnings = func(w enrich.Warning) {
		if node, is := strings.CutPrefix(w.Message, noAttributes); is {
			w.Message = withoutAttributes(st, strings.TrimSpace(node))
		}
		report.Warnings = append(report.Warnings, w)
	}
	limited, cancel := withTimeout(ctx, opt.Timeout)
	defer cancel()
	if opt.Explain {
		before := st.Clone()
		report.env = env
		report.history, err = explain.TraceFrom(limited, st, env, done)
		if err == nil && done == 0 {
			report.without, err = without(limited, before, st.CorrectionReport().Changed, env, opt.Simplified)
		}
	} else {
		if err = runFrom(limited, st, env, done); err == nil {
			pipeline.Finish(st)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("stopped: the graph was not finished after %v (GOCASSO_TIMEOUT_MINUTES): %w", opt.Timeout, err)
	}
	if err != nil {
		return err
	}
	return checkFlows(st, env)
}

// checkFlows warns of steps in the user's flows that are not drawn, such as those
// with a mistyped node.
//
// Upstream quirk (KW-201): nothing is said about them.
func checkFlows(st *enrich.State, env enrich.Env) error {
	flows := st.Annotations.Get("flows")
	if !st.Corrects(enrich.KW201) || flows == nil {
		return nil
	}
	if malformed := annot.CheckFlows(flows); malformed != nil {
		return nil //nolint:nilerr // step 8 has warned of it
	}
	resolved, err := annot.ResolveAnnotationNames(st.Annotations, st, env.Rules)
	if err != nil {
		return fmt.Errorf("names in the flows: %w", err)
	}
	found, err := annot.FlowWarnings(resolved.Get("flows"), st.Graph)
	if err != nil {
		return fmt.Errorf("check the flows: %w", err)
	}
	for _, text := range found {
		env.Warnf("add_annotations", "%s", annot.WithSuggestion(text, st.Graph))
	}
	return nil
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}
