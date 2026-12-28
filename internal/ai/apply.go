package ai

import (
	"errors"
	"fmt"
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

// fileFormat is the version of the annotation files we write.
const fileFormat = "0.2"

// Parse finds the annotation file in a model's reply and returns what of it
// can be used on the graph of st. An error is a [*ReplyError], or that there is
// no graph.
func Parse(reply string, st *enrich.State) (Suggestion, []Dropped, error) {
	scope, err := newScope(st)
	if err != nil {
		return Suggestion{}, nil, err
	}
	d, err := extractYAML(reply)
	if err != nil {
		return Suggestion{}, nil, err
	}
	c := checker{scope: scope}
	s := c.check(c.read(d))
	s.GeneratedBy = nil // the caller knows better than the model
	return s, c.dropped, nil
}

// Annotations returns the suggestion as an annotation dict, in the form of
// terravision.ai.yml. It is for [annot.ApplyAIAnnotations] only after a check:
// see [Suggestion.Apply].
func (s Suggestion) Annotations() *graph.Dict {
	d := &graph.Dict{}
	set := func(d *graph.Dict, key, text string) {
		if text != "" {
			d.Set(key, graph.Str(text))
		}
	}
	set(d, "format", fileFormat)
	set(d, "title", s.Title)

	add, connect := &graph.Dict{}, &graph.Dict{}
	link := func(from, to, label string) {
		targets, _ := connect.SetDefault(from, graph.NewList()).(*graph.List)
		if label == "" {
			targets.Append(graph.Str(to))
			return
		}
		entry := &graph.Dict{}
		entry.Set(to, graph.Str(label))
		targets.Append(entry)
	}
	for _, a := range s.Actors {
		attrs := &graph.Dict{}
		set(attrs, "label", a.Label)
		add.Set(a.Name, attrs)
		for _, arrow := range a.Arrows {
			link(a.Name, arrow.To, arrow.Label)
		}
	}
	for _, l := range s.Labels {
		link(l.From, l.To, l.Text)
	}
	flows := &graph.Dict{}
	for _, f := range s.Flows {
		flow, steps := &graph.Dict{}, graph.NewList()
		set(flow, "description", f.Description)
		set(flow, "color", f.Color)
		for _, step := range f.Steps {
			entry := &graph.Dict{}
			resource := step.Node
			if step.To != "" {
				resource += " -> " + step.To
			}
			set(entry, "resource", resource)
			set(entry, "xlabel", step.XLabel)
			set(entry, "detail", step.Detail)
			steps.Append(entry)
		}
		flow.Set("steps", steps)
		flows.Set(f.Name, flow)
	}
	for _, section := range []struct {
		key string
		d   *graph.Dict
	}{{"add", add}, {"connect", connect}, {"flows", flows}} {
		if section.d.Len() > 0 {
			d.Set(section.key, section.d)
		}
	}
	if by := s.GeneratedBy; by != nil {
		entry := &graph.Dict{}
		set(entry, "backend", by.Backend)
		set(entry, "model", by.Model)
		set(entry, "timestamp", by.Timestamp)
		d.Set("generated_by", entry)
	}
	return d
}

// Apply puts the suggestion on the finished graph of st, after checking it
// against that graph. What does not fit, or what the user's annotations decide
// already, is dropped and returned. applied is what was used.
//
// It adds the actors with their arrows, sets edge_labels, and puts the title and
// the flows into st.Annotations. If there is an error, st is as it was.
//
// Unlike apply_ai_annotations it does not apply the user's annotations a second
// time (KW-40) and keeps their fontsize and iconsize (KW-38).
func (s Suggestion) Apply(st *enrich.State) (applied Suggestion, dropped []Dropped, err error) {
	scope, err := newScope(st)
	if err != nil {
		return Suggestion{}, nil, err
	}
	c := checker{scope: scope}
	applied = c.yield(c.check(s), st)
	if applied.Empty() {
		return applied, c.dropped, nil
	}

	// Work on copies, so that nothing is half done if something goes wrong.
	work := &enrich.State{Graph: st.Graph.Clone(), Meta: st.Meta.DeepCopy(), Annotations: nil}
	if work.Meta == nil {
		work.Meta = &graph.Dict{}
	}
	if err := annot.ApplyAIAnnotations(work, applied.Annotations(), nil); err != nil {
		return Suggestion{}, c.dropped, fmt.Errorf("apply AI suggestions: %w", err)
	}
	for node := range st.Meta.All() {
		keepLabels(st.Meta.GetDict(node), work.Meta.GetDict(node))
	}
	if err := unharmed(st.Graph, work.Graph, applied.Actors); err != nil {
		return Suggestion{}, c.dropped, fmt.Errorf("apply AI suggestions: %w", err)
	}

	st.Graph, st.Meta = work.Graph, work.Meta
	merged := &graph.Dict{}
	for key, v := range st.Annotations.All() {
		merged.Set(key, v)
	}
	for _, key := range []string{"format", "title", "generated_by"} {
		if v := work.Annotations.Get(key); v != nil && !graph.Truthy(merged.Get(key)) {
			merged.Set(key, v)
		}
	}
	if ours := work.Annotations.GetDict("flows"); ours.Len() > 0 {
		flows := &graph.Dict{}
		for _, d := range []*graph.Dict{ours, merged.GetDict("flows")} {
			for name, flow := range d.All() {
				flows.Set(name, flow)
			}
		}
		merged.Set("flows", flows)
	}
	st.Annotations = merged
	return applied, c.dropped, nil
}

// yield drops what the user has decided.
func (c *checker) yield(s Suggestion, st *enrich.State) Suggestion {
	user := st.Annotations
	if s.Title != "" && graph.Truthy(user.Get("title")) {
		c.drop("title", s.Title, "your annotations have a title")
		s.Title = ""
	}
	if flows := user.Get("flows"); graph.Truthy(flows) {
		own, ok := flows.(*graph.Dict)
		s.Flows = slices.DeleteFunc(slices.Clone(s.Flows), func(f Flow) bool {
			if ok && !own.Has(f.Name) {
				return false
			}
			c.drop("flows", f.Name, "your annotations have this flow")
			return true
		})
	}
	s.Labels = slices.DeleteFunc(slices.Clone(s.Labels), func(l Label) bool {
		item := l.From + " -> " + l.To
		meta := st.Meta.Get(l.From)
		if _, ok := meta.(*graph.Dict); !ok && meta != nil {
			c.drop("connect", item, "%s has no attributes to put a label in", l.From)
			return true
		}
		labels := st.Meta.GetDict(l.From).Get("edge_labels")
		list, ok := labels.(*graph.List)
		if !ok && labels != nil {
			c.drop("connect", item, "the labels of %s are not a list", l.From)
			return true
		}
		if ok && labelled(list, l.To) {
			c.drop("connect", item, "has a label already")
			return true
		}
		return false
	})
	return s
}

// labelled reports whether a list of edge labels has a text for a target.
func labelled(labels *graph.List, target string) bool {
	return slices.ContainsFunc(labels.Items, func(v graph.Value) bool {
		d, ok := v.(*graph.Dict)
		return ok && graph.Truthy(d.Get(target))
	})
}

// keepLabels puts the edge labels that a node had before those it has now, which
// replaced them. An old entry without a text makes way for a new one with it.
func keepLabels(before, after *graph.Dict) {
	old, now := before.GetList("edge_labels"), after.GetList("edge_labels")
	if old == nil || now == nil || graph.PyEqual(old, now) {
		return
	}
	labels := graph.NewList()
	for _, v := range old.Items {
		target, d := v, (*graph.Dict)(nil)
		if entry, ok := v.(*graph.Dict); ok && entry.Len() > 0 {
			target, d = graph.Str(entry.Keys()[0]), entry
		}
		name, _ := target.(graph.Str)
		if !graph.Truthy(d.Get(string(name))) && labelled(now, string(name)) {
			continue
		}
		labels.Append(graph.DeepCopy(v))
	}
	labels.Append(now.Items...)
	after.Set("edge_labels", labels)
}

// unharmed is the promise of this package, checked on the result: every node is
// there with the same links, in the same order, and the only new ones are the
// actors.
func unharmed(before, after *graph.Graph, actors []Actor) error {
	for node, links := range before.All() {
		now, ok := after.Lookup(node)
		if !ok {
			return fmt.Errorf("refused: %s would be removed", node)
		}
		if !slices.Equal(links.Slice(), now.Slice()) {
			return fmt.Errorf("refused: the links of %s would change", node)
		}
	}
	if after.Len() != before.Len()+len(actors) {
		return errors.New("refused: nodes would be added that are no actors")
	}
	return nil
}
