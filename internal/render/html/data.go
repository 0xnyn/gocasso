package html

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
	"github.com/0xnyn/gocasso/internal/scene"
)

// page is the data for the script. Maps are written with sorted keys, so the
// same input gives the same page.
type page struct {
	Title string `json:"title"`
	// Planned says that the resources come from Terraform, not a graph file.
	Planned bool `json:"planned"`
	// Placeholder is the text of a hidden value.
	Placeholder string `json:"placeholder"`
	// Items are the boxes and arrows, by their id in the SVG.
	Items map[string]*item `json:"items"`
	// Resources are those of the code, by Terraform address.
	Resources map[string]resource `json:"resources"`
	Overlays  []layer             `json:"overlays"`
}

type item struct {
	Kind  string `json:"kind"` // node, container or edge
	Name  string `json:"name,omitempty"`
	Label string `json:"label,omitempty"`

	Parent   string   `json:"parent,omitempty"`
	Children []string `json:"children,omitempty"`
	// Links are the items at the other end of an arrow, Edges the arrows.
	Links []string `json:"links,omitempty"`
	Edges []string `json:"edges,omitempty"`

	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Text   string `json:"text,omitempty"`
	Both   bool   `json:"both,omitempty"`
	Dashed bool   `json:"dashed,omitempty"`
	Count  int    `json:"count,omitempty"`

	Steps []int `json:"steps,omitempty"`
	// Sources are the resources that the item shows.
	Sources []string `json:"sources,omitempty"`
	// Attrs are the attributes after enrichment.
	Attrs    json.RawMessage `json:"attrs,omitempty"`
	Instance *instance       `json:"instance,omitempty"`
	Badge    *badge          `json:"badge,omitempty"`
	// Inferred says that the resource was made up, and what that means.
	Inferred string `json:"inferred,omitempty"`
	// Note is something else to say, such as the unit that it is from.
	Note string `json:"note,omitempty"`
	// Missing is set for the box of a unit that is not drawn.
	Missing bool `json:"missing,omitempty"`
	// Unit is set for a line that stands for a dependency between units.
	Unit bool `json:"unit,omitempty"`
}

type instance struct {
	Number int `json:"number"`
	Total  int `json:"total"`
	// DrawnOnly marks copies that are one resource in the code.
	DrawnOnly bool `json:"drawnOnly,omitempty"`
}

type badge struct {
	Count    int    `json:"count"`
	Severity string `json:"severity"`
}

type resource struct {
	Module string          `json:"module"`
	Type   string          `json:"type"`
	Into   string          `json:"into,omitempty"`
	Items  []string        `json:"items,omitempty"`
	Attrs  json.RawMessage `json:"attrs"`
}

// layer is an overlay.
type layer struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Source string `json:"source"`
	// Alerts is the number of rows with a severity.
	Alerts  int              `json:"alerts"`
	Facts   map[string][]row `json:"facts"`
	Unknown map[string][]row `json:"unknown"`
	Loose   []row            `json:"loose"`
	Missing []string         `json:"missing"`

	// Marks are signs on the diagram, by the id of the item; Legend explains
	// them. NotDrawn lists what they leave out.
	Marks    map[string]sign `json:"marks,omitempty"`
	Legend   []legend        `json:"legend,omitempty"`
	NotDrawn []absent        `json:"notDrawn,omitempty"`
}

// sign is a mark and its place in the drawing.
type sign struct {
	Text  string  `json:"text"`
	Title string  `json:"title"`
	Fill  string  `json:"fill"`
	Ink   string  `json:"ink"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Size  float64 `json:"size"`
}

type legend struct {
	Text    string `json:"text"`
	Fill    string `json:"fill"`
	Ink     string `json:"ink"`
	Meaning string `json:"meaning"`
}

type absent struct {
	Address string `json:"address"`
	Note    string `json:"note,omitempty"`
}

type row struct {
	Label    string          `json:"label"`
	Text     string          `json:"text,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
	Severity string          `json:"severity,omitempty"`
	Link     string          `json:"link,omitempty"`
	Where    string          `json:"where,omitempty"`
}

func (r Renderer) data(s *scene.Scene, g *layout.Geometry) (*page, error) {
	d := &page{Placeholder: redact.Placeholder, Items: map[string]*item{}, Resources: map[string]resource{}, Overlays: []layer{}}
	d.Title = titleOf(s)
	var drawn []string
	at := map[string][]string{} // name to ids
	for i, b := range s.Boxes {
		it := &item{Kind: "node", Name: b.Name, Label: strings.TrimSpace(b.Label), Steps: numbers(b.Steps), Note: b.Note, Missing: b.Missing}
		if b.Kind == scene.Container {
			it.Kind = "container"
		}
		if b.Inferred {
			it.Inferred = scene.InferredNote
		}
		if b.Parent >= 0 {
			it.Parent = s.Boxes[b.Parent].ID
		}
		for _, c := range b.Children {
			it.Children = append(it.Children, s.Boxes[c].ID)
		}
		for _, e := range s.Edges {
			switch i {
			case e.From:
				it.Edges, it.Links = append(it.Edges, e.ID), appendNew(it.Links, s.Boxes[e.To].ID)
			case e.To:
				it.Edges, it.Links = append(it.Edges, e.ID), appendNew(it.Links, s.Boxes[e.From].ID)
			}
		}
		if err := d.add(b.ID, it); err != nil {
			return nil, err
		}
		if b.Name != "" {
			drawn = append(drawn, b.Name)
			at[b.Name] = append(at[b.Name], b.ID)
		}
	}
	for _, e := range s.Edges {
		it := &item{
			Kind: "edge", Name: e.Name, From: s.Boxes[e.From].ID, To: s.Boxes[e.To].ID, Text: e.Text,
			Both: e.Both, Dashed: e.Dashed, Count: e.Count, Steps: numbers(e.Steps),
			Unit: e.Kind == scene.UnitLink,
		}
		if err := d.add(e.ID, it); err != nil {
			return nil, err
		}
		if e.Name != "" {
			drawn = append(drawn, e.Name)
			at[e.Name] = append(at[e.Name], e.ID)
		}
	}
	if err := r.details(d, overlay.NewPlanIndex(r.State, append([]string{}, drawn...)), at); err != nil {
		return nil, err
	}
	return d, r.signs(d, s, g)
}

func (d *page) add(id string, it *item) error {
	if _, ok := d.Items[id]; ok || id == "" {
		return fmt.Errorf("the id %q is not unique", id)
	}
	d.Items[id] = it
	return nil
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

func numbers(steps []scene.Step) []int {
	var out []int
	for _, s := range steps {
		out = append(out, s.Number)
	}
	return out
}

func titleOf(s *scene.Scene) string {
	var words []string
	for _, it := range s.Title.Items {
		if t, ok := it.(scene.Text); ok {
			words = append(words, t.S)
		}
	}
	if len(words) == 0 {
		return "Architecture diagram"
	}
	return strings.Join(words, " ")
}

// details adds what is known about the resources.
func (r Renderer) details(d *page, x *overlay.Index, at map[string][]string) error {
	d.Planned = x.Planned()
	marks := overlay.PlanMarks(r.State)
	for _, address := range x.Addresses() {
		a, err := graph.ParseAddress(address)
		if err != nil {
			return err
		}
		res := resource{Module: a.ModulePath(), Type: a.Type, Into: x.MergedInto(address), Attrs: json.RawMessage("{}")}
		for _, node := range x.Nodes(address) {
			res.Items = append(res.Items, at[node]...)
		}
		if d.Planned {
			m, known := marks[address]
			attrs := r.Redactor.Attributes(r.State.OriginalMeta.GetDict(x.Key(address)), m.Sensitive)
			res.Attrs = encode(r.present(attrs, []overlay.Marks{m}, known))
		}
		d.Resources[address] = res
	}
	copies := map[string]int{}
	for name := range at {
		copies[baseOf(name)]++
	}
	for name, ids := range at {
		sources := x.Sources(name)
		var own []overlay.Marks
		var masks []graph.Value
		known := len(sources) > 0
		for _, address := range sources {
			m, ok := marks[address]
			known = known && ok
			own = append(own, m)
			masks = append(masks, m.Sensitive)
		}
		meta := r.State.NodeMeta(name)
		if meta.Len() == 0 && len(sources) > 0 {
			// Upstream does not move the attributes of a node it redraws as
			// another type.
			meta = r.State.NodeMeta(x.Key(sources[0]))
		}
		var attrs json.RawMessage
		if meta.Len() > 0 {
			attrs = encode(r.present(r.Redactor.Loose(meta, masks...), own, known))
		}
		for _, id := range ids {
			it := d.Items[id]
			it.Sources, it.Attrs, it.Instance = sources, attrs, instanceOf(name, copies)
			if it.Instance != nil && len(sources) == 1 {
				a, err := graph.ParseAddress(sources[0])
				it.Instance.DrawnOnly = err == nil && a.Key.Kind == graph.NoKey
			}
		}
	}
	badges := map[string]overlay.Badge{}
	for _, o := range r.Overlays {
		p := x.Place(o)
		for name := range at {
			if b := p.Badge(name); b.Count > 0 {
				badges[name] = badges[name].Add(b)
			}
		}
		d.Overlays = append(d.Overlays, layerOf(o, p))
	}
	for name, b := range badges {
		for _, id := range at[name] {
			d.Items[id].Badge = &badge{b.Count, b.Severity.String()}
		}
	}
	return nil
}

func layerOf(o overlay.Overlay, p overlay.Placed) layer {
	l := layer{
		ID: o.ID, Title: o.Title, Source: o.Source, Facts: map[string][]row{}, Unknown: map[string][]row{},
		Loose: rowsOf(o.Loose), Missing: append([]string{}, p.Missing...),
	}
	for address, facts := range p.Resources {
		for _, f := range facts {
			l.Facts[address] = append(l.Facts[address], rowsOf(f.Rows)...)
		}
	}
	for _, f := range p.Unknown {
		l.Unknown[f.Address] = append(l.Unknown[f.Address], rowsOf(f.Rows)...)
	}
	count := func(rows []overlay.Row) {
		for _, r := range rows {
			if r.Severity != overlay.None {
				l.Alerts++
			}
		}
	}
	count(o.Loose)
	for _, f := range o.Facts {
		count(f.Rows)
	}
	return l
}

func rowsOf(rows []overlay.Row) []row {
	out := []row{}
	for _, r := range rows {
		x := row{Label: r.Label, Text: r.Text, Link: r.Link, Where: r.Where}
		if r.Severity != overlay.None {
			x.Severity = r.Severity.String()
		}
		if r.Text == "" {
			x.Value = encode(r.Value)
		}
		out = append(out, x)
	}
	return out
}

// baseOf is a name without the number of a copy and the index of an instance:
// this[1]~2 and this[0]~1 are copies of one thing.
func baseOf(name string) string {
	base := overlay.Address(name)
	if a, err := graph.ParseAddress(base); err == nil {
		return a.Resource().String()
	}
	return base
}

func instanceOf(name string, copies map[string]int) *instance {
	a, err := graph.ParseAddress(name)
	if err != nil || a.Copy == 0 {
		return nil
	}
	return &instance{Number: a.Copy, Total: max(copies[baseOf(name)], a.Copy)}
}
