package enrich

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// Step changes the state the way one step of the reference does.
//
// It returns an error where the reference stops with a TerravisionError, and
// the context's error if a long loop is cancelled. After an error the state is
// undefined.
type Step func(ctx context.Context, st *State, env Env) error

// Env is what a step may use besides the state. Pass it by value; the tables
// are shared and must not be changed.
type Env struct {
	// Rules are the provider's tables and handlers: AWS_GROUP_NODES of the
	// reference is Rules.Tables.GroupNodes.
	Rules *rules.Provider
	// Common are the tables that providers share.
	Common *model.Common
	// Warnings receives what the reference prints; nil discards it.
	Warnings func(Warning)
	// Options are the user's choices.
	Options Options
}

// Options are what the reference takes from its flags, its environment and its
// process. Steps never look there themselves: whoever owns the process, the
// command line, fills them. Start from [DefaultOptions]; the zero value has no
// node limit.
//
// The goldens were recorded with Debug and Replay set, in an empty working
// directory and without any TV_ or TF_VAR_ variables.
type Options struct {
	// MaxNodes is the most nodes the graph may grow to (TV_MAX_NODES); 0 means
	// no limit.
	MaxNodes int
	// Debug is the reference's --debug flag. It leaves a trace in
	// [State].VariableMap, which nothing reads later.
	Debug bool
	// Replay is set when the input is a tfdata.json rather than a fresh plan
	// ("already_processed" in the reference); see [FromReplay].
	Replay bool
	// WorkDir is the absolute folder that a relative [State].CodePath or
	// Agentcore starts from: the reference's current directory. If it is empty,
	// relative paths are not looked at.
	WorkDir string
	// Agentcore is TV_AGENTCORE: the path of an agentcore.json to use, or "off".
	// If empty, the file is searched for from State.CodePath.
	Agentcore string
	// TFVars are the TF_VAR_ environment variables, by the name of the Terraform
	// variable; see [TFVarsFrom].
	TFVars map[string]string
	// Corrections are the mistakes of the reference to correct. None by default,
	// so that a result is the reference's unless the caller asks for another:
	// a product should ask for [DefaultCorrections].
	Corrections Corrections
}

// TFVarsFrom picks the TF_VAR_ variables out of an environment in the form of
// os.Environ, for [Options].TFVars.
func TFVarsFrom(environ []string) map[string]string {
	vars := map[string]string{}
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		if name, ok := strings.CutPrefix(name, "TF_VAR_"); ok {
			vars[name] = value
		}
	}
	return vars
}

// DefaultOptions returns the reference's defaults, without any correction.
func DefaultOptions(common *model.Common) Options {
	return Options{MaxNodes: common.Tables.MaxNodes}
}

// Warning is a message for the user about something a step could not do as
// asked. It does not stop the run.
type Warning struct {
	Step    string // the upstream name of the step
	Message string
}

// Warnf reports a warning from a step.
func (e Env) Warnf(step, format string, args ...any) {
	if e.Warnings != nil {
		e.Warnings(Warning{Step: step, Message: fmt.Sprintf(format, args...)})
	}
}

// NewEnv returns an environment for the provider of a state, with default
// options and no warnings sink.
func NewEnv(st *State) (Env, error) {
	p, err := rules.Lookup(st.Provider())
	if err != nil {
		return Env{}, fmt.Errorf("enrich: %w", err)
	}
	common := rules.Common()
	return Env{Rules: p, Common: common, Options: DefaultOptions(common)}, nil
}

// StepInfo describes one step. The list of all steps, in order, is that of
// package steps/pipeline.
type StepInfo struct {
	Number int    // from 1, as in the oracle's file names
	Module string // Python module of the original
	Name   string // Python function of the original
	Run    Step   // nil until the step is ported
}

// ErrNotImplemented means that a step has not been ported yet, at all or for the
// provider of the state.
var ErrNotImplemented = errors.New("not implemented")

// PanicError is a panic in a step: a mistake in the port, or an input so
// malformed that the reference would end with an exception too. The step's own
// checks return other errors.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Apply runs the step on the state, with the corrections of the options, which
// it records in the state. A panic in it becomes a [*PanicError].
func (s StepInfo) Apply(ctx context.Context, st *State, env Env) (err error) {
	if s.Run == nil {
		return fmt.Errorf("step %02d %s: %w", s.Number, s.Name, ErrNotImplemented)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("before step %02d %s: %w", s.Number, s.Name, err)
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("step %02d %s: %w", s.Number, s.Name, &PanicError{Value: p, Stack: debug.Stack()})
		}
	}()
	st.UseCorrections(env.Options.Corrections)
	if say := env.Warnings; say != nil {
		env.Warnings = func(w Warning) {
			if st != nil && st.corrections.tilde != "" {
				w.Message = strings.ReplaceAll(w.Message, st.corrections.tilde, "~")
			}
			say(w)
		}
	}
	if err := s.Run(ctx, st, env); err != nil {
		return fmt.Errorf("step %02d %s: %w", s.Number, s.Name, err)
	}
	return nil
}

// eksService is the node that the automatic annotations put next to every EKS
// cluster.
const eksService = "aws_eks_service.eks"

// Finish sorts the graph, as the reference does after the last step.
//
// Upstream quirk (KW-195): a target can be listed twice, which its own
// validator rejects.
//
// Upstream quirk (KW-196): the plan's EKS cluster has a second icon next to it,
// a service that is in no code. In auto mode that is what the copies of the
// cluster hang on, and it stays.
func Finish(st *State) {
	st.showTildes()
	if st.Corrects(KW196) && doublesClusters(st) {
		st.DeleteNode(eksService, true, true)
		st.MarkCorrected(KW196)
	}
	if st.Corrects(KW195) {
		for _, links := range st.Graph.All() {
			once := graph.NewNames()
			once.AppendNew(links.Slice()...)
			if once.Len() < links.Len() {
				links.Replace(once.Slice())
				st.MarkCorrected(KW195)
			}
		}
	}
	if st.Corrects(KW49) {
		settleTargets(st)
	}
	if st.Corrects(KW207) {
		oneContainer(st)
	}
	if st.Corrects(KW133) {
		dropIdleGroups(st)
	}
	st.Graph = graph.SortGraph(st.Graph)
}

// dropIdleGroups removes security groups that hold nothing but other such groups.
// What they protect is in copies of them by then, and a group that protects
// nothing goes in the reference too; it only does not see this through another.
//
// Upstream quirk (KW-133): the rule from one group to another keeps both.
func dropIdleGroups(st *State) {
	const group = "aws_security_group"
	for {
		idle := slices.DeleteFunc(st.Graph.Keys(), func(n string) bool {
			return graph.TypeOf(n) != group || st.Graph.Get(n).Len() > 0
		})
		if len(idle) == 0 {
			return
		}
		for _, n := range idle {
			st.DeleteNode(n, true, false)
			st.MarkCorrected(KW133)
		}
	}
}

// settleTargets is the correction of KW-49: targets that are not nodes, which a
// graph file should not have. Mostly they are resources that were numbered after
// something was linked to them. Then the link goes to all copies, or if a box
// has them, to those that are in no other box, unless it is to one of them
// already or they link back. Any other target becomes a node, as it does when the file is read.
//
// Upstream quirk (KW-49): the export has such targets.
func settleTargets(st *State) {
	copies := map[string][]string{}
	for node := range st.Graph.All() {
		base := resourceName(node)
		copies[base] = append(copies[base], node)
	}
	boxes := boxTypes(st)
	boxed := map[string]bool{}
	for node, links := range st.Graph.All() {
		if boxes[graph.TypeOf(node)] {
			for _, target := range links.All() {
				boxed[target] = true
			}
		}
	}
	for _, node := range st.Graph.Keys() {
		links := st.Graph.Get(node)
		for _, target := range links.Slice() {
			if st.Graph.Has(target) {
				continue
			}
			st.MarkCorrected(KW49)
			drawn := copies[resourceName(target)]
			if len(drawn) == 0 {
				st.Graph.SetLinks(target)
				continue
			}
			links.Remove(target)
			if slices.ContainsFunc(drawn, links.Contains) {
				continue
			}
			for _, instance := range drawn {
				// Two links for one dependency would be a two-way arrow (KW-01).
				back := st.Graph.Get(instance).Contains(node)
				if instance != node && !back && (!boxes[graph.TypeOf(node)] || !boxed[instance]) {
					links.AppendNew(instance)
				}
			}
		}
	}
}

// resourceName is a node without index and copy number. Unlike
// [graph.BaseAddress] it reads keys with a bracket or a "~" in them (KW-175).
func resourceName(node string) string {
	if a, err := graph.ParseAddress(node); err == nil {
		return a.Resource().String()
	}
	return graph.BaseAddress(node)
}

// doublesClusters reports whether the EKS service only points at clusters of
// the plan, and nothing else but boxes points at it.
func doublesClusters(st *State) bool {
	targets := st.Graph.Get(eksService)
	if targets.Len() == 0 || st.OriginalGraph.Has(eksService) {
		return false
	}
	for _, to := range targets.All() {
		if graph.TypeOf(to) != "aws_eks_cluster" || !st.OriginalGraph.Has(to) {
			return false
		}
	}
	for node, links := range st.Graph.All() {
		if links.Contains(eksService) && !strings.HasSuffix(graph.TypeOf(node), "_group") {
			return false
		}
	}
	return true
}

// Export returns the finished graph as the reference's graphdata command writes
// it; see [graph.ExportJSON].
//
// With the correction of KW-07 it leaves out the resources that are marked with
// [InferredKey], which are not in the plan, and boxes that hold nothing else.
func Export(st *State) []byte {
	return graph.ExportJSON(Exported(st), graph.Provider(st.Provider()))
}

// Exported returns the part of the finished graph that [Export] writes. It is
// not to be changed.
func Exported(st *State) *graph.Graph {
	g := st.Graph
	if st.Corrects(KW07) {
		g = withoutInferred(st)
	}
	if st.Corrects(KW104) {
		g = inPublicOrder(st, g)
	}
	return g
}

// inPublicOrder is the correction of KW-104: the lists of the export are in the
// order of the names that the export has.
//
// Upstream quirk (KW-104): they are sorted before the types get their tv_ names.
func inPublicOrder(st *State, g *graph.Graph) *graph.Graph {
	compare := func(a, b string) int { return strings.Compare(graph.PublicName(a), graph.PublicName(b)) }
	sorted := g.Clone()
	changed := false
	for _, links := range sorted.All() {
		if list := links.Slice(); !slices.IsSortedFunc(list, compare) {
			slices.SortStableFunc(list, compare)
			links.Replace(list)
			changed = true
		}
	}
	if !changed {
		return g
	}
	st.MarkCorrected(KW104)
	return sorted
}

// InferredKey is the attribute that marks a node as made up: a resource that is
// not in the plan and usually comes with one that is, such as a log group with
// a function. It is only set with the correction of KW-07.
const InferredKey = "_inferred"

func withoutInferred(st *State) *graph.Graph {
	g := st.Graph.Clone()
	var gone []string
	held := map[string]bool{} // boxes that nothing is left in go too
	boxes := boxTypes(st)
	for node, links := range g.All() {
		if graph.Truthy(st.NodeMeta(node).Get(InferredKey)) {
			gone = append(gone, node)
		} else if boxes[graph.TypeOf(node)] && links.Len() > 0 && !st.OriginalGraph.Has(node) {
			held[node] = true
		}
	}
	for len(gone) > 0 {
		for _, node := range gone {
			g.Delete(node)
		}
		for _, links := range g.All() {
			links.Replace(slices.DeleteFunc(links.Slice(), func(l string) bool { return slices.Contains(gone, l) }))
		}
		gone = nil
		for box := range held {
			if g.Has(box) && g.Get(box).Len() == 0 {
				gone = append(gone, box)
			}
		}
	}
	return g
}

// boxTypes returns the types that the provider draws as boxes.
func boxTypes(st *State) map[string]bool {
	boxes := map[string]bool{}
	if p, err := rules.Lookup(st.Provider()); err == nil {
		for _, kind := range p.Tables.GroupNodes {
			boxes[kind] = true
		}
	}
	return boxes
}
