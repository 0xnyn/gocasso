package build

import (
	"fmt"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
)

// PlanLines describes what would be drawn with [Options.Reference], one box, node or arrow a line, and
// returns the warnings.
func PlanLines(st *enrich.State) (lines, warnings []string, err error) {
	provider := st.Provider()
	if provider == "" {
		p, err := graph.ProviderOfGraph(st.Graph)
		if err != nil {
			return nil, nil, err
		}
		provider = string(p)
	}
	p, err := rules.Lookup(provider)
	if err != nil {
		return nil, nil, err
	}
	table, err := icons.For(provider)
	if err != nil {
		return nil, nil, err
	}
	d := plan(st, p, rules.Common(), table, true, nil, func(f string, args ...any) { warnings = append(warnings, fmt.Sprintf(f, args...)) })
	name := func(box int) string {
		switch box {
		case canvas:
			return ""
		case cloud:
			return "cloud"
		}
		return d.boxes[box].name
	}
	for i, b := range d.boxes {
		lines = append(lines, fmt.Sprintf("box %s in %s", name(i), name(b.parent)))
	}
	for _, n := range d.nodes {
		lines = append(lines, fmt.Sprintf("node %s in %s edge=%t", n.name, name(n.parent), n.edge))
	}
	for _, a := range d.arrows {
		style := "solid"
		switch {
		case a.kind != nodeArrow:
			style = ""
		case a.dashed:
			style = "dashed"
		case a.invisible:
			style = "invis"
		}
		lines = append(lines, fmt.Sprintf("arrow %s -> %s both=%t %s %d %q", a.from, a.to, a.both, style, a.kind, a.text))
	}
	return lines, warnings, nil
}
