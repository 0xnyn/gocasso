package ai

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

// ReplyError is a reply that is not an annotation file.
type ReplyError struct {
	Reason string
	// Reply is everything the model said, for the user to look at.
	Reply string
}

func (e *ReplyError) Error() string { return "the model's reply cannot be used: " + e.Reason }

// topLevel are the keys an annotation file may start with.
func topLevel() []string {
	return []string{"format", "title", "add", "connect", "disconnect", "update", "remove", "flows", "generated_by"}
}

func startsFile(line string) bool {
	line = strings.TrimSpace(line)
	return slices.ContainsFunc(topLevel(), func(key string) bool { return strings.HasPrefix(line, key+":") })
}

// extractYAML finds the annotation file in a model's reply and decodes it: the
// first fenced block that is one, or else everything from the first line that
// starts with a known key.
//
// A block that is indented as a whole is moved to the left. Nothing else is
// repaired: the reference moves any line that starts with "title:" to the first
// column, also the title of a node, which changes the meaning of good files.
func extractYAML(reply string) (*graph.Dict, error) {
	fail := func(format string, args ...any) (*graph.Dict, error) {
		return nil, &ReplyError{Reason: fmt.Sprintf(format, args...), Reply: reply}
	}
	text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(reply)
	// Reasoning models may think aloud first, in drafts of the answer.
	if i := strings.LastIndex(text, "</think>"); i >= 0 {
		text = text[i+len("</think>"):]
	}
	if strings.TrimSpace(text) == "" {
		return fail("it is empty")
	}
	lines := strings.Split(text, "\n")
	var firstErr error
	for _, block := range fenced(lines) {
		d, err := decodeFile(block)
		if err == nil {
			return d, nil
		}
		if firstErr == nil && slices.ContainsFunc(block, startsFile) {
			firstErr = err
		}
	}
	if firstErr != nil {
		return fail("%v", firstErr)
	}
	start := slices.IndexFunc(lines, startsFile)
	if start < 0 {
		return fail("there is no annotation file in it")
	}
	d, err := decodeFile(lines[start:])
	if err != nil {
		return fail("%v", err)
	}
	return d, nil
}

// fenced returns the content of the ``` blocks. The last one need not end.
func fenced(lines []string) [][]string {
	var blocks [][]string
	start := -1
	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "```") {
			continue
		}
		if start < 0 {
			start = i + 1
		} else {
			blocks = append(blocks, lines[start:i])
			start = -1
		}
	}
	if start >= 0 {
		blocks = append(blocks, lines[start:])
	}
	return blocks
}

func decodeFile(lines []string) (*graph.Dict, error) {
	v, err := annot.DecodeYAML([]byte(strings.Join(dedent(lines), "\n") + "\n"))
	if err != nil {
		return nil, fmt.Errorf("it is not valid YAML: %w", err)
	}
	d, ok := v.(*graph.Dict)
	if !ok || !slices.ContainsFunc(d.Keys(), func(k string) bool { return slices.Contains(topLevel(), k) }) {
		return nil, errors.New("it is not an annotation file")
	}
	return d, nil
}

// dedent removes the white space that all lines start with, empty ones aside.
func dedent(lines []string) []string {
	common, first := "", true
	for _, line := range lines {
		text := strings.TrimLeft(line, " \t")
		if text == "" {
			continue
		}
		indent := line[:len(line)-len(text)]
		if first {
			common, first = indent, false
		}
		for !strings.HasPrefix(indent, common) {
			common = common[:len(common)-1]
		}
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.TrimPrefix(line, common)
		if strings.TrimSpace(line) == "" {
			out[i] = ""
		}
	}
	return out
}

// read makes a Suggestion of an annotation dict. What has no place in one is
// dropped here; whether the rest fits the graph is for check.
func (c *checker) read(d *graph.Dict) Suggestion {
	var s Suggestion
	for key, v := range d.All() {
		if v == nil {
			continue
		}
		switch key {
		case "format", "add", "connect":
		case "title":
			s.Title = c.scalar("title", "", v)
		case "flows":
			s.Flows = c.readFlows(v)
		case "generated_by":
			if by, ok := v.(*graph.Dict); ok {
				s.GeneratedBy = &GeneratedBy{
					Backend:   c.scalar(key, "backend", by.Get("backend")),
					Model:     c.scalar(key, "model", by.Get("model")),
					Timestamp: c.scalar(key, "timestamp", by.Get("timestamp")),
				}
			}
		case "remove", "disconnect", "update":
			items := []string{""}
			switch v := v.(type) {
			case *graph.Dict:
				items = v.Keys()
			case *graph.List:
				items = nil
				for _, item := range v.Items {
					items = append(items, graph.PyStr(item))
				}
			}
			for _, item := range items {
				c.drop(key, item, "a suggestion cannot %s anything", key)
			}
		default:
			c.drop(key, "", "there is no such section")
		}
	}
	s.Actors = c.readActors(d.Get("add"))
	c.readConnect(d.Get("connect"), &s)
	return s
}

// scalar is the text of a value, or "" for one that is not a text or number.
func (c *checker) scalar(section, item string, v graph.Value) string {
	switch v.(type) {
	case nil:
		return ""
	case graph.Str, graph.Int, *graph.BigInt, graph.Float:
		return graph.PyStr(v)
	}
	c.drop(section, item, "expected a text, not %s", shorten(graph.PyRepr(v), maxShown))
	return ""
}

func (c *checker) readActors(v graph.Value) (actors []Actor) {
	switch v := v.(type) {
	case nil:
	case *graph.List:
		for _, item := range v.Items {
			if name, ok := item.(graph.Str); ok {
				actors = append(actors, Actor{Name: string(name)})
			} else {
				c.drop("add", graph.PyStr(item), "expected the name of an actor")
			}
		}
	case *graph.Dict:
		for name, attrs := range v.All() {
			a := Actor{Name: name}
			switch attrs := attrs.(type) {
			case nil:
			case *graph.Dict:
				for key, v := range attrs.All() {
					if key == "label" {
						a.Label = c.scalar("add", name, v)
					} else {
						c.drop("add", name, "only a label can be set, not %s", shorten(key, maxShown))
					}
				}
			default:
				a.Label = c.scalar("add", name, attrs)
			}
			actors = append(actors, a)
		}
	default:
		c.drop("add", "", "expected a mapping")
	}
	return actors
}

// readConnect sorts the connect section into arrows of the actors that the same
// file adds and labels for everything else.
func (c *checker) readConnect(v graph.Value, s *Suggestion) {
	if v == nil {
		return
	}
	connect, ok := v.(*graph.Dict)
	if !ok {
		c.drop("connect", "", "expected a mapping of sources")
		return
	}
	for from, targets := range connect.All() {
		add := func(to, label string) { s.Labels = append(s.Labels, Label{from, to, label}) }
		if i := slices.IndexFunc(s.Actors, func(a Actor) bool { return a.Name == from }); i >= 0 {
			add = func(to, label string) {
				s.Actors[i].Arrows = append(s.Actors[i].Arrows, ActorArrow{to, label})
			}
		}
		entries := []graph.Value{targets}
		if l, ok := targets.(*graph.List); ok {
			entries = l.Items
		}
		for _, entry := range entries {
			switch entry := entry.(type) {
			case nil:
			case graph.Str:
				add(string(entry), "")
			case *graph.Dict:
				for to, label := range entry.All() {
					add(to, c.scalar("connect", from+" -> "+to, label))
				}
			default:
				c.drop("connect", from, "expected a target, not %s", shorten(graph.PyRepr(entry), maxShown))
			}
		}
	}
}

func (c *checker) readFlows(v graph.Value) (flows []Flow) {
	all, ok := v.(*graph.Dict)
	if !ok {
		c.drop("flows", "", "expected a mapping of flows")
		return nil
	}
	for name, v := range all.All() {
		d, ok := v.(*graph.Dict)
		if !ok {
			c.drop("flows", name, "expected a mapping")
			continue
		}
		f := Flow{Name: name}
		for key, v := range d.All() {
			switch key {
			case "description":
				f.Description = c.scalar("flows", name, v)
			case "color":
				f.Color = c.scalar("flows", name, v)
			case "steps":
				f.Steps = c.readSteps(name, v)
			default:
				c.drop("flows", name, "a flow has no %s", shorten(key, maxShown))
			}
		}
		flows = append(flows, f)
	}
	return flows
}

func (c *checker) readSteps(flow string, v graph.Value) (steps []FlowStep) {
	if v == nil {
		return nil
	}
	list, ok := v.(*graph.List)
	if !ok {
		c.drop("flows", flow, "steps must be a list")
		return nil
	}
	for i, v := range list.Items {
		item := fmt.Sprintf("step %d of %s", i+1, flow)
		var step FlowStep
		switch v := v.(type) {
		case graph.Str:
			step = c.stepOf(string(v))
		case *graph.Dict:
			step = c.stepOf(c.scalar("flows", item, v.Get("resource")))
			for key, value := range v.All() {
				switch key {
				case "resource":
				case "xlabel":
					step.XLabel = c.scalar("flows", item, value)
				case "detail":
					step.Detail = c.scalar("flows", item, value)
				default:
					c.drop("flows", item, "a step has no %s", shorten(key, maxShown))
				}
			}
		default:
			c.drop("flows", item, "expected a mapping")
			continue
		}
		steps = append(steps, step)
	}
	return steps
}

// stepOf reads "node" or "node -> node". A node's own key may hold "->".
func (c *checker) stepOf(resource string) FlowStep {
	if _, ok := c.find(resource); ok {
		return FlowStep{Node: resource}
	}
	from, to, _ := strings.Cut(resource, "->")
	return FlowStep{Node: strings.TrimSpace(from), To: strings.TrimSpace(to)}
}
