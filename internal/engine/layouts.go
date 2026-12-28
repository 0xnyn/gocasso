package engine

import (
	"fmt"
	"strings"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/dot"
	"github.com/0xnyn/gocasso/internal/layout/layered"
)

// DefaultLayout is the layout engine used if none is named.
const DefaultLayout = "layered"

// taggedLayout is an engine that is only in programs built with a tag, because
// its library is under the Eclipse Public License.
type taggedLayout struct {
	name, tag string
	engine    layout.Engine // nil if it is not in this one
}

func taggedLayouts() []taggedLayout {
	return []taggedLayout{{"elk", "elk", elkEngine()}, {"graphviz", "graphvizwasm", graphvizEngine()}}
}

// Layouts returns the names of the layout engines in this program, the default
// first.
func Layouts() []string {
	names := []string{DefaultLayout}
	for _, t := range taggedLayouts() {
		if t.engine != nil {
			names = append(names, t.name)
		}
	}
	return append(names, "dot")
}

func layoutEngine(name string) (layout.Engine, error) {
	switch name {
	case "", DefaultLayout:
		return layered.Engine{}, nil
	case "dot":
		return dot.Engine{}, nil
	}
	for _, t := range taggedLayouts() {
		switch {
		case t.name != name:
		case t.engine == nil:
			return nil, fmt.Errorf("the layout engine %q is not in this program; it takes one built with: go build -tags %s. There are %s",
				name, t.tag, strings.Join(Layouts(), ", "))
		default:
			return t.engine, nil
		}
	}
	return nil, fmt.Errorf("unknown layout engine %q; there are %s", name, strings.Join(Layouts(), ", "))
}
