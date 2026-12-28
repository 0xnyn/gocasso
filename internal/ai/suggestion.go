package ai

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Suggestion is all that a model can propose. It can add actors, with arrows
// that start at them, and text; there is no field that would remove or change a
// node, an arrow or an attribute.
//
// A Suggestion is not trusted, however it was made: [Suggestion.Apply] checks it
// against the graph.
type Suggestion struct {
	Title string
	// Labels are texts for arrows that the graph has.
	Labels []Label
	// Actors are nodes for what is outside the cloud, such as the users.
	Actors []Actor
	Flows  []Flow
	// GeneratedBy says where the suggestion comes from; nil if unknown.
	GeneratedBy *GeneratedBy
}

// Label is the text on the arrow between two nodes.
type Label struct{ From, To, Text string }

// Actor is a node to add. Its name must be one of those that the prompt offers.
type Actor struct {
	Name string
	// Label may be empty.
	Label string
	// Arrows lead from the actor to nodes of the graph.
	Arrows []ActorArrow
}

// ActorArrow is an arrow from an actor. Label may be empty.
type ActorArrow struct{ To, Label string }

// Flow is a numbered sequence of steps.
type Flow struct {
	Name, Description, Color string
	Steps                    []FlowStep
}

// FlowStep is a step at a node or, if To is set, on the arrow between two.
type FlowStep struct{ Node, To, XLabel, Detail string }

// GeneratedBy says what made a suggestion.
type GeneratedBy struct{ Backend, Model, Timestamp string }

// Dropped is a part of a suggestion that is not used, or not as it was.
type Dropped struct {
	// Section is the key of the annotation file: "connect", "flows"...
	Section string
	// Item says which part.
	Item string
	// Reason completes the sentence "Item: ...".
	Reason string
}

func (d Dropped) String() string {
	if d.Item == "" {
		return fmt.Sprintf("AI %s: %s", d.Section, d.Reason)
	}
	return fmt.Sprintf("AI %s: %s: %s", d.Section, d.Item, d.Reason)
}

// Texts returns all that the suggestion would write on the diagram.
func (s Suggestion) Texts() []string {
	texts := []string{s.Title}
	for _, l := range s.Labels {
		texts = append(texts, l.Text)
	}
	for _, a := range s.Actors {
		texts = append(texts, a.Label)
		for _, arrow := range a.Arrows {
			texts = append(texts, arrow.Label)
		}
	}
	for _, f := range s.Flows {
		texts = append(texts, f.Name, f.Description, f.Color)
		for _, step := range f.Steps {
			texts = append(texts, step.XLabel, step.Detail)
		}
	}
	return texts
}

// renamed returns the suggestion with other names for the nodes of the graph.
func (s Suggestion) renamed(name func(string) string) Suggestion {
	s.Labels = slices.Clone(s.Labels)
	for i := range s.Labels {
		s.Labels[i].From, s.Labels[i].To = name(s.Labels[i].From), name(s.Labels[i].To)
	}
	s.Actors = slices.Clone(s.Actors)
	for i := range s.Actors {
		s.Actors[i].Arrows = slices.Clone(s.Actors[i].Arrows)
		for j := range s.Actors[i].Arrows {
			s.Actors[i].Arrows[j].To = name(s.Actors[i].Arrows[j].To)
		}
	}
	s.Flows = slices.Clone(s.Flows)
	for i := range s.Flows {
		s.Flows[i].Steps = slices.Clone(s.Flows[i].Steps)
		for j := range s.Flows[i].Steps {
			step := &s.Flows[i].Steps[j]
			step.Node = name(step.Node)
			if step.To != "" {
				step.To = name(step.To)
			}
		}
	}
	return s
}

// Empty reports whether there is nothing in the suggestion to apply.
func (s Suggestion) Empty() bool {
	return s.Title == "" && len(s.Labels) == 0 && len(s.Actors) == 0 && len(s.Flows) == 0
}

// Summary says in one line what the suggestion has.
func (s Suggestion) Summary() string {
	var parts []string
	if s.Title != "" {
		parts = append(parts, "a title")
	}
	count := func(n int, one, many string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	count(len(s.Labels), "arrow label", "arrow labels")
	count(len(s.Actors), "actor", "actors")
	count(len(s.Flows), "flow", "flows")
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

// The longest texts that are kept, in characters. The prompt asks for much
// less.
const (
	maxTitle  = 200
	maxLabel  = 200
	maxDetail = 1000
	maxShown  = 120 // of a name in a message
)

// colour is what a flow may have as its colour: #rgb, #rrggbb or a name.
var colour = regexp.MustCompile(`^(#[0-9A-Fa-f]{3}|#[0-9A-Fa-f]{6}|[A-Za-z]{3,20})$`)

// checker checks one suggestion and collects what it drops.
type checker struct {
	*scope
	dropped []Dropped
}

func (c *checker) drop(section, item, format string, args ...any) {
	c.dropped = append(c.dropped, Dropped{section, shorten(item, maxShown), fmt.Sprintf(format, args...)})
}

// check returns the part of s that the scope allows. It does not change s.
func (c *checker) check(s Suggestion) Suggestion {
	out := Suggestion{Title: c.text("title", "title", s.Title, maxTitle), GeneratedBy: s.GeneratedBy}

	labels := slices.Clone(s.Labels)
	for _, a := range s.Actors {
		name, known := c.find(a.Name)
		if known {
			c.drop("add", a.Name, "is in the diagram already")
			for _, arrow := range a.Arrows {
				labels = append(labels, Label{name, arrow.To, arrow.Label})
			}
			continue
		}
		if kept, ok := c.actor(a, out.Actors); ok {
			out.Actors = append(out.Actors, kept)
		}
	}

	seen := map[[2]string]bool{}
	for _, l := range labels {
		item := l.From + " -> " + l.To
		from, okFrom := c.find(l.From)
		to, okTo := c.find(l.To)
		text := c.text("connect", item, l.Text, maxLabel)
		switch {
		case !okFrom:
			c.drop("connect", item, "%s is not in the diagram", shorten(l.From, maxShown))
		case !okTo:
			c.drop("connect", item, "%s is not in the diagram", shorten(l.To, maxShown))
		case !c.graph.Get(from).Contains(to):
			c.drop("connect", item, "there is no such arrow, and a suggestion cannot add one")
		case c.isBox(from):
			c.drop("connect", item, "%s is a box; what it links to is its content", from)
		case strings.Contains(from, "*"):
			// It would be taken for a pattern, and match other nodes.
			c.drop("connect", item, `a name with "*" cannot be labelled`)
		case text == "":
			c.drop("connect", item, "has no label")
		case seen[[2]string{from, to}]:
			c.drop("connect", item, "has a label already")
		default:
			seen[[2]string{from, to}] = true
			out.Labels = append(out.Labels, Label{from, to, text})
		}
	}

	for _, f := range s.Flows {
		if kept, ok := c.flow(f, out); ok {
			out.Flows = append(out.Flows, kept)
		}
	}
	return out
}

// find returns the name of a node as the graph has it. Files may use the public
// names of types.
func (c *checker) find(name string) (string, bool) {
	if c.graph.Has(name) {
		return name, true
	}
	name = graph.InternalName(name)
	return name, c.graph.Has(name)
}

func (c *checker) actor(a Actor, others []Actor) (Actor, bool) {
	switch {
	case !slices.Contains(c.actors, a.Name):
		c.drop("add", a.Name, "only these can be added: %s", orNone(c.actors))
		c.dropArrows(a)
		return Actor{}, false
	case slices.ContainsFunc(others, func(o Actor) bool { return o.Name == a.Name }):
		c.drop("add", a.Name, "is added twice")
		c.dropArrows(a)
		return Actor{}, false
	}
	out := Actor{Name: a.Name, Label: c.text("add", a.Name, a.Label, maxLabel)}
	for _, arrow := range a.Arrows {
		item := a.Name + " -> " + arrow.To
		to, ok := c.find(arrow.To)
		switch {
		case !ok:
			c.drop("connect", item, "%s is not in the diagram", shorten(arrow.To, maxShown))
		case c.isBox(to):
			c.drop("connect", item, "%s is a box; an actor needs a resource", to)
		case slices.ContainsFunc(out.Arrows, func(o ActorArrow) bool { return o.To == to }):
			c.drop("connect", item, "is there twice")
		default:
			out.Arrows = append(out.Arrows, ActorArrow{to, c.text("connect", item, arrow.Label, maxLabel)})
		}
	}
	if len(out.Arrows) == 0 {
		c.drop("add", a.Name, "has no arrow to a resource")
		return Actor{}, false
	}
	return out, true
}

func (c *checker) dropArrows(a Actor) {
	for _, arrow := range a.Arrows {
		c.drop("connect", a.Name+" -> "+arrow.To, "%s is not added", shorten(a.Name, maxShown))
	}
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "none in this diagram"
	}
	return strings.Join(names, ", ")
}

func (c *checker) flow(f Flow, s Suggestion) (Flow, bool) {
	name := tidy(f.Name)
	if name == "" {
		c.drop("flows", "", "a flow has no name")
		return Flow{}, false
	}
	name = c.text("flows", name, name, maxLabel)
	if slices.ContainsFunc(s.Flows, func(o Flow) bool { return o.Name == name }) {
		c.drop("flows", name, "there are two flows of this name")
		return Flow{}, false
	}
	out := Flow{Name: name, Description: c.text("flows", name, f.Description, maxDetail), Color: f.Color}
	if f.Color != "" && !colour.MatchString(f.Color) {
		c.drop("flows", name, "%q is not a colour", shorten(f.Color, maxShown))
		out.Color = ""
	}
	for i, step := range f.Steps {
		item := fmt.Sprintf("step %d of %s", i+1, name)
		kept, problem := c.step(step, s.Actors)
		if problem != "" {
			c.drop("flows", item, "%s", problem)
			continue
		}
		kept.XLabel = c.text("flows", item, step.XLabel, maxLabel)
		kept.Detail = c.text("flows", item, step.Detail, maxDetail)
		out.Steps = append(out.Steps, kept)
	}
	if len(out.Steps) == 0 {
		c.drop("flows", name, "has no steps that can be shown")
		return Flow{}, false
	}
	return out, true
}

// step finds what a step is about. An arrow may be named in either direction;
// its badge is the same.
func (c *checker) step(step FlowStep, actors []Actor) (out FlowStep, problem string) {
	find := func(name string) (string, bool) {
		if slices.ContainsFunc(actors, func(a Actor) bool { return a.Name == name }) {
			return name, true
		}
		return c.find(name)
	}
	linked := func(from, to string) bool {
		return c.graph.Get(from).Contains(to) || slices.ContainsFunc(actors, func(a Actor) bool {
			return a.Name == from && slices.ContainsFunc(a.Arrows, func(arrow ActorArrow) bool { return arrow.To == to })
		})
	}
	node, ok := find(step.Node)
	if !ok {
		return out, shorten(step.Node, maxShown) + " is not in the diagram"
	}
	if step.To == "" {
		if strings.Contains(node, " -> ") {
			return out, node + " would be taken for an arrow"
		}
		return FlowStep{Node: node}, ""
	}
	to, ok := find(step.To)
	if !ok {
		return out, shorten(step.To, maxShown) + " is not in the diagram"
	}
	if !linked(node, to) && !linked(to, node) {
		return out, fmt.Sprintf("there is no arrow between %s and %s", node, to)
	}
	return FlowStep{Node: node, To: to}, ""
}

// text returns s on one line and within a limit.
func (c *checker) text(section, item, s string, limit int) string {
	s = tidy(s)
	if utf8.RuneCountInString(s) > limit {
		c.drop(section, item, "a text was shortened to %d characters", limit)
		s = shorten(s, limit)
	}
	return s
}

// tidy puts s on one line and takes out what cannot be seen: control characters
// and those that change the direction of writing or hide text.
func tidy(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.IsControl(r):
			return ' '
		case r == '\u200d': // joins emoji
			return r
		case unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs) || r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func shorten(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return firstRunes(s, limit-1) + "…"
}
