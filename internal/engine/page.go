package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
	"github.com/0xnyn/gocasso/internal/render/html"
	"github.com/0xnyn/gocasso/internal/scene"
)

// PageOptions are the choices for facts about resources, which the html format
// shows besides the diagram.
type PageOptions struct {
	// ShowSensitive turns off the hiding of secrets. It is an error for a state of
	// strict mode.
	ShowSensitive bool
	// StateFile is a Terraform state, for the values that were deployed: the
	// output of terraform show -json or of terraform state pull. "" is none.
	StateFile string
	// Drift compares the state in StateFile with the plan (--drift).
	Drift bool
	// Changes shows what the plan does with each resource (--changes).
	Changes bool
	// CostFile is the output of infracost breakdown --format json (--cost), or "".
	CostFile string
	// FindingsFiles are results of security scanners: SARIF, or the JSON of
	// Checkov or Trivy.
	FindingsFiles []string
	// Security runs a scanner on the plan: auto, checkov or trivy. "" is none.
	Security string
	// WorkDir is where the files that findings name are searched for if they
	// are not in the source folder. "" means nowhere.
	WorkDir string
}

// Page holds what the html format shows besides the diagram, and marks for all
// formats. The zero value and nil add nothing.
type Page struct {
	// Overlays are the facts, for other uses such as the MCP server.
	Overlays []overlay.Overlay

	// marks are what the overlays show on the diagram itself.
	marks    []pageMarks
	redactor *redact.Redactor
	// strict is nil unless the state is one of strict mode, and original is the state
	// with all values, to compare.
	strict   *overlay.Strict
	original *enrich.State
}

// pageMarks are the marks of one overlay. The choice is its name in [MarkChoices].
type pageMarks struct {
	choice, id string
	signs      html.Signs
}

// NoMarks is the choice of [RenderOptions].Marks that draws none.
const NoMarks = "none"

// MarkChoices returns what formats other than html can show on the diagram, in
// the order in which they go first, and [NoMarks].
func MarkChoices() []string { return []string{"changes", "drift", "cost", NoMarks} }

// CheckMarks returns an error for an unknown choice of marks; "" is the first
// there is.
func CheckMarks(choice string) error {
	if choice == "" || slices.Contains(MarkChoices(), choice) {
		return nil
	}
	return fmt.Errorf("unknown marks %q; there are %s", choice, strings.Join(MarkChoices(), ", "))
}

// sceneMarks returns the marks for a scene, which has room for those of one
// overlay.
func (p *Page) sceneMarks(choice string) (map[string]scene.Mark, error) {
	if err := CheckMarks(choice); err != nil || p == nil || choice == NoMarks {
		return nil, err
	}
	for _, m := range p.marks {
		if choice != "" && m.choice != choice {
			continue
		}
		out := map[string]scene.Mark{}
		for node, x := range m.signs.Marks {
			out[node] = scene.Mark{Text: x.Text, Tone: string(x.Tone), Title: x.Title}
		}
		return out, nil
	}
	if choice != "" {
		return nil, fmt.Errorf("there are no marks for %s, because it was not asked for", choice)
	}
	return nil, nil
}

// CheckSecurity returns an error for an unknown scanner, before any work is
// done.
func CheckSecurity(choice string) error { return overlay.CheckScanner(choice) }

// NewPage reads the facts for a state. The messages tell the user what was
// found, what does not fit the diagram, and to be careful with the result.
func NewPage(ctx context.Context, st *enrich.State, opt PageOptions) (*Page, []string, error) {
	strict, original := overlay.StrictOf(st)
	if strict != nil && opt.ShowSensitive {
		return nil, nil, errShown("--show-sensitive")
	}
	p := &Page{redactor: overlay.NewRedactor(st, opt.ShowSensitive), strict: strict, original: original}
	var messages []string
	x := overlay.NewPlanIndex(st, overlay.Visible(st)) // also with what the plan deletes
	if opt.Changes {
		notes, err := p.addChanges(x, st)
		if err != nil {
			return nil, nil, err
		}
		messages = append(messages, notes...)
	}
	if opt.Drift && opt.StateFile == "" {
		return nil, nil, errors.New("a comparison with the state needs a state file")
	}
	if opt.StateFile != "" {
		data, err := os.ReadFile(filepath.Clean(opt.StateFile))
		if err != nil {
			return nil, nil, fmt.Errorf("read state: %w", err)
		}
		o, err := overlay.ReadState(opt.StateFile, graph.UTF8(data), p.redactor)
		if err != nil {
			return nil, nil, err
		}
		o.Source = filepath.Base(opt.StateFile) // folders of this machine are nobody's business
		deployed := o
		if strict != nil {
			o = strict.Overlay(o)
		}
		p.Overlays = append(p.Overlays, o)
		messages = append(messages, stateMessages(x.Place(o), strict != nil)...)
		if opt.Drift {
			drift, err := overlay.ReadDrift(original, deployed, p.redactor)
			if err != nil {
				return nil, nil, err
			}
			if strict != nil {
				drift = strict.Drift(drift)
				messages = append(messages, "strict redaction compares only the values that it shows with the state; others are listed as not compared")
			}
			p.Overlays = append(p.Overlays, drift.Overlay)
			p.marks = append(p.marks, pageMarks{"drift", drift.Overlay.ID, html.Signs{Marks: drift.Marks(x.Place(drift.Overlay))}})
			messages = append(messages, "compared with the state: "+drift.Summary())
		}
	}
	if opt.CostFile != "" {
		notes, err := p.addCosts(x, st, opt.CostFile)
		if err != nil {
			return nil, nil, err
		}
		messages = append(messages, notes...)
	}
	if opt.Security != "" {
		scanner, data, err := overlay.Scan(ctx, opt.Security, original.Plan, overlay.ScanTimeout)
		if err != nil {
			return nil, nil, err
		}
		o, err := overlay.ReadFindings("the output of "+scanner, data, p.redactor, nil)
		if err != nil {
			return nil, nil, err
		}
		messages = append(messages, p.addFindings(x, o)...)
	}
	for _, file := range opt.FindingsFiles {
		data, err := os.ReadFile(filepath.Clean(file))
		if err != nil {
			return nil, nil, fmt.Errorf("read findings: %w", err)
		}
		root, others := sourceFolders(st, opt.WorkDir)
		o, err := overlay.ReadFindings(file, graph.UTF8(data), p.redactor, overlay.SourceLocator(root, append(others, filepath.Dir(file))...))
		if err != nil {
			return nil, nil, err
		}
		messages = append(messages, p.addFindings(x, o)...)
	}
	return p, messages, nil
}

func (p *Page) addChanges(x *overlay.Index, st *enrich.State) ([]string, error) {
	if st.Plan.Len() == 0 {
		return nil, errors.New("the changes need a Terraform plan, which a graph file does not have")
	}
	diff := overlay.ReadPlan(p.original, p.redactor)
	if p.strict != nil {
		diff = p.strict.Changes(diff)
	}
	p.Overlays = append(p.Overlays, diff.Overlay)
	notes := []string{"the plan: " + diff.Summary()}
	placed := diff.Place(x)
	signs := html.Signs{Marks: placed.Marks()}
	var missing []string
	for _, c := range placed.NotDrawn {
		signs.NotDrawn = append(signs.NotDrawn, html.NotDrawn{Address: c.Address, Note: c.Action.String() + ": " + x.WhyNotDrawn(c.Address)})
		missing = append(missing, c.Address+" ("+c.Action.String()+")")
	}
	p.marks = append(p.marks, pageMarks{"changes", diff.Overlay.ID, signs})
	if len(missing) > 0 {
		notes = append(notes, "changes to resources that are not in the diagram: "+some(missing))
	}
	return notes, nil
}

func (p *Page) addCosts(x *overlay.Index, st *enrich.State, file string) ([]string, error) {
	data, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return nil, fmt.Errorf("read costs: %w", err)
	}
	costs, err := overlay.ReadCosts(file, graph.UTF8(data), p.redactor)
	if err != nil {
		return nil, err
	}
	if p.strict != nil {
		costs = p.strict.Costs(costs)
	}
	p.Overlays = append(p.Overlays, costs.Overlay)
	placed := costs.Place(x, st.Graph, overlay.BoxesOf(st))
	p.marks = append(p.marks, pageMarks{"cost", costs.Overlay.ID, html.Signs{Marks: placed.Marks()}})
	var notes []string
	if costs.Total != nil {
		notes = append(notes, fmt.Sprintf("costs: %s %s a month, %s", costs.Total.FloatString(2), costs.Currency, count(len(costs.Items), "resource")))
	}
	if len(placed.Unknown) > 0 {
		notes = append(notes, "costs of "+count(len(placed.Unknown), "resource")+" that the code does not have")
	}
	return append(notes, costs.Notes...), nil
}

// sourceFolders returns the folder with the root module, if there is just one,
// and others where source files may be.
func sourceFolders(st *enrich.State, workDir string) (root string, others []string) {
	var paths []string
	switch v := st.CodePath.(type) {
	case graph.Str:
		paths = []string{string(v)}
	case *graph.List:
		for _, item := range v.Items {
			if s, ok := item.(graph.Str); ok {
				paths = append(paths, string(s))
			}
		}
	}
	for i, p := range paths {
		if !filepath.IsAbs(p) {
			if workDir == "" {
				paths[i] = ""
				continue
			}
			paths[i] = filepath.Join(workDir, p)
		}
	}
	if len(paths) == 1 {
		root, paths = paths[0], nil
	}
	return root, append(paths, workDir)
}

func (p *Page) addFindings(x *overlay.Index, o overlay.Overlay) []string {
	if p.strict != nil {
		o = p.strict.Overlay(o)
	}
	n := 0
	for _, other := range p.Overlays {
		if strings.HasPrefix(other.ID, overlay.FindingsID) {
			n++
		}
	}
	if n > 0 {
		o.ID = fmt.Sprintf("%s-%d", overlay.FindingsID, n+1)
		o.Title += ": " + o.Source
	}
	p.Overlays = append(p.Overlays, o)
	return findingMessages(x.Place(o), o)
}

func stateMessages(p overlay.Placed, strict bool) []string {
	about := "secrets are hidden as far as they can be recognised, but ARNs, IDs and endpoints are not: share it with care"
	if strict {
		about = "strict redaction hides all of them but sizes, places, address ranges, ports, versions, numbers and switches"
	}
	messages := []string{fmt.Sprintf("the html format shows deployed values of %s; %s", count(len(p.Resources), "resource"), about)}
	var unknown []string
	for _, f := range p.Unknown {
		unknown = append(unknown, f.Address)
	}
	if len(unknown) > 0 {
		messages = append(messages, "in the state but not in the code: "+some(slices.Compact(unknown)))
	}
	if len(p.Missing) > 0 {
		messages = append(messages, "in the code but not in the state: "+some(p.Missing))
	}
	return messages
}

func findingMessages(p overlay.Placed, o overlay.Overlay) []string {
	counts := map[overlay.Severity]int{}
	add := func(rows []overlay.Row) {
		for _, r := range rows {
			counts[r.Severity]++
		}
	}
	add(o.Loose)
	for _, f := range o.Facts {
		add(f.Rows)
	}
	text := fmt.Sprintf("%s: %s on %s", o.Source, count(o.Rows(), "finding"), count(len(p.Resources), "resource"))
	var parts []string
	for s := overlay.Critical; s > overlay.None; s-- {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], strings.ToLower(s.String())))
		}
	}
	if len(parts) > 0 {
		text += " (" + strings.Join(parts, ", ") + ")"
	}
	messages := []string{text}
	switch {
	case strings.EqualFold(o.Source, "checkov") && counts[overlay.Unrated] > 0 && counts[overlay.Unrated] == o.Rows():
		messages = append(messages, "Checkov rates findings only with a Prisma Cloud API key; Trivy rates them without one")
	case slices.ContainsFunc(o.Facts, func(f overlay.Fact) bool { return f.Match == overlay.ByName }):
		messages = append(messages, "some findings do not name the module of their resource, and are shown on every resource with that type and name")
	}
	if n := len(o.Loose) + len(p.Unknown); n > 0 {
		messages = append(messages, count(n, "place")+" could not be matched to a resource; the page lists them")
	}
	return messages
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func some(names []string) string {
	const limit = 10
	if len(names) > limit {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
	}
	return strings.Join(names, ", ")
}

// pageRenderer returns what writes the html format.
func pageRenderer(opt RenderOptions) html.Renderer {
	r := html.Renderer{Generator: opt.Footer.Generator, State: opt.state}
	if opt.Page != nil {
		r.Overlays, r.Redactor = opt.Page.Overlays, opt.Page.redactor
		r.Signs = map[string]html.Signs{}
		for _, m := range opt.Page.marks {
			r.Signs[m.id] = m.signs
		}
	}
	return r
}
