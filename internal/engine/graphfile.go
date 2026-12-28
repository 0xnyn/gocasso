package engine

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene/build"
	"github.com/0xnyn/gocasso/internal/validate"
)

// GraphOptions say how to read a graph file.
type GraphOptions struct {
	// Annotations is the path of an annotation file, or "".
	Annotations string
	// Simplified leaves out networks and other detail (--simplified).
	Simplified bool
	// Corrections are those for the annotations; the zero value reads them as
	// TerraVision does.
	Corrections Corrections
	// Limits are the sizes above which the file is refused; the zero value has
	// none.
	Limits graph.Limits
	// Warn receives messages for the user; nil discards them.
	Warn func(message string)
}

// LoadGraph reads a graph file (.tvg.json) into a state that [Render] draws. A
// graph file is drawn as written: no enrichment step runs. Its annotations may
// label arrows, set attributes and describe flows.
func LoadGraph(path string, opt GraphOptions) (*enrich.State, error) {
	warn := opt.Warn
	if warn == nil {
		warn = func(string) {}
	}
	data, err := opt.Limits.ReadFile(path)
	if err != nil {
		return nil, readError("read graph", err)
	}
	v, repeated, err := graph.DecodeJSONKeys(graph.UTF8(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if d, ok := v.(*graph.Dict); ok && d.Has("all_resource") {
		return nil, fmt.Errorf("%s: %w", path, graph.ErrDebugDump)
	}
	if err := opt.Limits.CheckValue(v); err != nil { // before anything that takes long
		return nil, graph.Named(path, err)
	}
	g, err := graph.LoadValue(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// Upstream quirk (KW-48): only the validator looks at the addresses.
	corrected := false
	lost := validate.Repeated(repeated)
	if opt.Corrections.Has(enrich.KW48) {
		if len(lost) > 0 {
			return nil, notValid(path, lost)
		}
		if corrected, err = checkGraph(path, v, g, warn); err != nil {
			return nil, err
		}
	}
	for _, w := range lost {
		warn(w + " Only the last one is drawn.")
	}
	st := &enrich.State{
		Graph: g, Meta: &graph.Dict{}, Annotations: &graph.Dict{}, Extras: &graph.Dict{},
		// Two nodes that list each other are one line with two arrowheads.
		BidirectionalEdges: graph.MutualPairs(g),
	}
	if _, err := graph.ProviderOfGraph(g); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	st.UseCorrections(opt.Corrections)
	if corrected {
		st.MarkCorrected(enrich.KW48)
	}
	if opt.Annotations != "" {
		if _, err := os.Stat(opt.Annotations); err != nil {
			return nil, fmt.Errorf("read annotations: %w", err)
		}
		if err := annotateGraph(st, opt.Annotations, warn); err != nil {
			return nil, err
		}
	}
	if opt.Simplified {
		if err := Simplify(st); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return st, nil
}

// checkGraph refuses a file that validate finds errors in. Targets that are listed
// twice only give a warning, and are left out of the graph.
func checkGraph(path string, v graph.Value, g *graph.Graph, warn func(string)) (corrected bool, err error) {
	problems, warnings := validate.Structure(v)
	if len(problems) > 0 {
		return false, notValid(path, problems)
	}
	for _, w := range warnings {
		warn(w)
	}
	for _, links := range g.All() {
		once := graph.NewNames()
		once.AppendNew(links.Slice()...)
		links.Replace(once.Slice())
	}
	return len(warnings) > 0, nil
}

// ValidateGraph checks a graph file as validate.Graph does, and what that cannot
// see: that it is within the limits, that no node is there twice, and that all of
// it gets into the picture. An error means that the file could not be read, and is
// an [ErrNotJSON] if it is no JSON.
func ValidateGraph(path string, limits graph.Limits) (validate.Report, error) {
	data, err := limits.ReadFile(path)
	if err != nil {
		return validate.Report{}, readError("read graph", err)
	}
	v, repeated, err := graph.DecodeJSONKeys(graph.UTF8(data))
	if err != nil {
		return validate.Report{}, notJSON{fmt.Errorf("%s: %w", path, err)}
	}
	return CheckGraph(v, repeated, limits), nil
}

// CheckGraph is [ValidateGraph] for a file that is decoded already, with what
// graph.DecodeJSONKeys found in it.
func CheckGraph(v graph.Value, repeated []graph.RepeatedKey, limits graph.Limits) validate.Report {
	if err := limits.CheckValue(v); err != nil {
		return validate.Report{Errors: []string{graph.Named("The graph", err).Error() + "."}}
	}
	report := validate.Graph(v)
	report.Errors = append(validate.Repeated(repeated), report.Errors...)
	if !report.OK() {
		return validate.Report{Errors: report.Errors}
	}
	omitted, err := omittedNodes(v)
	if err != nil {
		report.Warnings = append(report.Warnings, "The graph cannot be drawn: "+err.Error()+".")
		return report
	}
	// Most have a warning that says why already.
	omitted = slices.DeleteFunc(omitted, func(node string) bool {
		return slices.ContainsFunc(report.Warnings, func(w string) bool { return strings.HasPrefix(w, node+" is drawn as a line") })
	})
	if len(omitted) > 0 {
		report.Warnings = append(report.Warnings, "Not in the picture: "+strings.Join(omitted, ", ")+".")
	}
	return report
}

// omittedNodes returns the nodes of a valid graph file that a drawing would not
// show, except for hidden types.
func omittedNodes(v graph.Value) ([]string, error) {
	g, err := graph.LoadValue(v)
	if err != nil {
		return nil, err
	}
	st := &enrich.State{
		Graph: g, Meta: &graph.Dict{}, Annotations: &graph.Dict{}, Extras: &graph.Dict{}, BidirectionalEdges: graph.MutualPairs(g),
	}
	return Omitted(st)
}

// Omitted returns the nodes of a finished graph that its diagram would not show,
// except for those of hidden types. There should be none.
func Omitted(st *enrich.State) ([]string, error) {
	var omitted []string
	_, err := build.Build(st, build.Options{Omitted: func(nodes []string) { omitted = nodes }})
	return omitted, err
}

// ErrNotJSON says that a file is no JSON at all.
var ErrNotJSON = errors.New("not JSON")

type notJSON struct{ error }

func (notJSON) Is(target error) bool { return target == ErrNotJSON }
func (e notJSON) Unwrap() error      { return e.error }

func notValid(path string, problems []string) error {
	return fmt.Errorf("%s is not a valid graph:\n%s", path, strings.Join(problems, "\n"))
}

func annotateGraph(st *enrich.State, path string, warn func(string)) error {
	var err error
	st.Annotations, err = annot.LoadGraphAnnotations(path, st.Graph, annot.DecodeYAML, warn)
	if err != nil {
		return err
	}
	labels, err := annot.ApplyEdgeLabels(st, st.Annotations.Get("connect"))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	updates, err := annot.ApplyAttributeUpdates(st, st.Annotations.Get("update"))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, w := range append(labels, updates...) {
		warn(w)
	}
	return nil
}

// Simplify is what --simplified does to a finished state: networks, IAM detail
// and copies of one resource are left out.
func Simplify(st *enrich.State) error {
	env, err := environment(st)
	if err != nil {
		return err
	}
	return shaping.Simplify(st, env)
}

// environment is enrich.NewEnv, also for a graph file, whose provider is not
// recorded in the state.
func environment(st *enrich.State) (enrich.Env, error) {
	p, err := providerOf(st)
	if err != nil {
		return enrich.Env{}, err
	}
	common := rules.Common()
	return enrich.Env{Rules: p, Common: common, Options: enrich.DefaultOptions(common)}, nil
}

func providerOf(st *enrich.State) (*rules.Provider, error) {
	name := st.Provider()
	if name == "" {
		p, err := graph.ProviderOfGraph(st.Graph)
		if err != nil {
			return nil, err
		}
		name = string(p)
	}
	return rules.Lookup(name)
}
