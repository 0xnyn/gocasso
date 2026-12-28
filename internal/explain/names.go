package explain

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// The steps work with TerraVision's internal names, and so does everything in a
// [Report] and an [Explanation]. A graph file, and so the output of gocasso
// graph, has the exported ones: aws_fargate is tv_aws_fargate there. Queries can
// have either, and texts for people have the exported ones.

// address finds the names of nodes in a text.
var address = regexp.MustCompile(`(?:module\.[A-Za-z0-9_-]+(?:\[[^\]]*\])?\.)*[a-z][a-z0-9_]*\.[A-Za-z0-9_-]+(?:\[[^\]]*\])*(?:~[0-9]+)?`)

// exported replaces internal names in a text. The first time that one occurs, it
// follows in parentheses.
func exported(text string) string {
	seen := map[string]bool{}
	return address.ReplaceAllStringFunc(text, func(name string) string {
		public := graph.PublicName(name)
		if public == name || seen[name] {
			return public
		}
		seen[name] = true
		return public + " (" + name + ")"
	})
}

// exportedLink is an exported link, without the internal names.
func exportedLink(link string) string {
	ends := strings.Split(link, " -> ")
	for i, end := range ends {
		ends[i] = graph.PublicName(end)
	}
	return strings.Join(ends, " -> ")
}

// lookup is find for a name in either form.
func (r *Report) lookup(query string) ([]string, error) {
	query = strings.TrimSpace(query)
	names, err := r.find(query)
	if err == nil {
		return names, nil
	}
	if internal := graph.InternalName(query); internal != query {
		if names, err := r.find(internal); err == nil {
			return names, nil
		}
	}
	return nil, err
}

// Answer is what there is to say about one of several queries: explanations, or
// an error.
type Answer struct {
	Query string
	Found []Explanation
	Err   error
	// Planned are the planned resources, by address, that the query means without
	// naming one: all instances of a resource, or all resources of a module.
	Planned []string
	// Module is set if the query is the path of a module.
	Module bool

	report *Report
}

// Text is the answer for a terminal, a block for each explanation. More, if
// not nil, returns lines to add to a block. If the query means several
// resources, it starts with their number; those of a module are only listed,
// each with what became of it, since there can be many.
func (a Answer) Text(more func(Explanation) string) string {
	if a.Err != nil {
		return ""
	}
	var blocks []string
	switch {
	case a.Module:
		noun := "resources"
		if len(a.Planned) == 1 {
			noun = "resource"
		}
		return fmt.Sprintf("%s: %d %s in the plan\n%s", a.Query, len(a.Planned), noun, exported(a.report.listed(a.Planned)))
	case len(a.Planned) > 1:
		blocks = append(blocks, fmt.Sprintf("%s: %d instances in the plan\n", a.Query, len(a.Planned)))
	}
	for _, x := range a.Found {
		text := x.Text()
		if more != nil {
			text += more(x)
		}
		blocks = append(blocks, text)
	}
	return strings.Join(blocks, "\n")
}

// listed has a line for each planned resource: the nodes that show it, or that
// there is none.
func (r *Report) listed(planned []string) string {
	var b strings.Builder
	for _, address := range planned {
		var now []string
		status := string(Gone)
		names, _ := r.find(address)
		for _, name := range names {
			switch x := r.Node(name); x.Status {
			case Gone:
				now = append(now, x.NowAs...)
			case Hidden:
				status = string(Hidden)
			case InGraph, OnlyLinked, LeftOut: // the last is only for links
				now = append(now, name)
			}
		}
		slices.Sort(now)
		if now = slices.Compact(now); len(now) > 0 {
			status = "in the graph"
			if len(now) > 1 || now[0] != address {
				status += " as " + list(now)
			}
		}
		fmt.Fprintf(&b, "  %s: %s\n", address, status)
	}
	return b.String()
}

// ExplainAll answers every query, in order. The error joins those of the
// answers, so it is nil if nothing was unknown, and the good answers are there
// all the same.
func (r *Report) ExplainAll(queries ...string) ([]Answer, error) {
	answers := make([]Answer, len(queries))
	errs := make([]error, len(queries))
	for i, q := range queries {
		found, err := r.Explain(q)
		answers[i], errs[i] = Answer{Query: strings.TrimSpace(q), Found: found, Err: err, report: r}, err
		if err == nil {
			answers[i].Planned, answers[i].Module = r.expand(answers[i].Query)
		}
	}
	return answers, errors.Join(errs...)
}

// expand returns the planned resources that a query means without naming one: the
// instances of a resource whose index, or that of a module around it, is left
// out, and the resources of a module. Without any module path the resource can be
// in every module. It is nil for a node, for a resource of the plan, and for a
// graph file.
func (r *Report) expand(query string) (planned []string, isModule bool) {
	if _, ok := r.links[query]; ok {
		return nil, false
	}
	want, err := graph.ParseAddress(query)
	if err != nil {
		// A module path alone is no address, but one with a resource behind it is.
		if want, err = graph.ParseAddress(query + ".any.any"); err != nil || len(want.Module) == 0 {
			return nil, false
		}
		isModule = true
	} else if _, ok := r.plan[query]; ok || want.Copy > 0 {
		return nil, false
	}
	inModule := func(a graph.Address, whole bool) bool {
		if len(a.Module) < len(want.Module) || whole && len(a.Module) > len(want.Module) {
			return false
		}
		for i, w := range want.Module {
			if h := a.Module[i]; w.Name != h.Name || w.Key.Kind != graph.NoKey && w.Key.String() != h.Key.String() {
				return false
			}
		}
		return true
	}
	var found, anywhere []graph.Address
	for address := range r.plan {
		a, err := graph.ParseAddress(address)
		if err != nil {
			continue
		}
		if isModule {
			if a.Mode == graph.Managed && inModule(a, false) {
				found = append(found, a)
			}
			continue
		}
		if a.Mode != want.Mode || a.Type != want.Type || a.Name != want.Name ||
			want.Key.Kind != graph.NoKey && want.Key.String() != a.Key.String() {
			continue
		}
		if inModule(a, true) {
			found = append(found, a)
		} else if len(want.Module) == 0 {
			anywhere = append(anywhere, a)
		}
	}
	if len(found) == 0 {
		found = anywhere
	}
	slices.SortFunc(found, func(a, b graph.Address) int {
		return cmp.Or(cmp.Compare(a.ModulePath(), b.ModulePath()), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Key.Int, b.Key.Int), cmp.Compare(a.Key.Str, b.Key.Str))
	})
	for _, a := range found {
		planned = append(planned, a.String())
	}
	return planned, isModule && len(planned) > 0
}
