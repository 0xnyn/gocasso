package handlers

import (
	"context"
	"fmt"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// Fault is what a ported function panics with where the original raises an
// exception that nothing catches, such as a KeyError. Such places are deep
// inside loops over loosely typed data, so an error result on every helper
// would bury the port. [Guard] turns a Fault into an ordinary error; no other
// panic is caught.
type Fault struct{ message string }

func (f *Fault) Error() string { return f.message }

// Raise stops the running step with an error. Call it only from functions that
// run under [Guard]; everything in a [Registry] does.
func Raise(format string, args ...any) {
	panic(&Fault{message: fmt.Sprintf(format, args...)})
}

// Guard returns the step with each [Fault] turned into the step's error.
func Guard(step enrich.Step) enrich.Step {
	return func(ctx context.Context, st *enrich.State, env enrich.Env) (err error) {
		defer catch(&err)
		return step(ctx, st, env)
	}
}

func catch(err *error) {
	switch p := recover().(type) {
	case nil:
	case *Fault:
		*err = p
	default:
		panic(p)
	}
}

// Links is tfdata["graphdict"][node]: the live list of links. A node that is
// not in the graph is a [Fault].
func Links(st *enrich.State, node string) *graph.Names {
	links, ok := st.Graph.Lookup(node)
	if !ok {
		Raise("node %q is not in the graph", node)
	}
	return links
}

// Meta is tfdata["meta_data"].get(node, {}) where a dict method is called on the
// result: nil, which reads as empty, if the node has no entry, and a [Fault] if
// the entry is not a dict.
func Meta(st *enrich.State, node string) *graph.Dict {
	v, ok := st.Meta.Lookup(node)
	if !ok {
		return nil
	}
	meta, ok := v.(*graph.Dict)
	if !ok {
		Raise("the metadata of %q is %.80s, not a dict", node, graph.PyRepr(v))
	}
	return meta
}

// CopyMeta is copy.deepcopy(tfdata["meta_data"].get(node, {})).
func CopyMeta(st *enrich.State, node string) *graph.Dict {
	if meta := st.NodeMeta(node); meta != nil {
		return meta.DeepCopy()
	}
	return &graph.Dict{}
}

// SetMeta is tfdata["meta_data"][node] = meta.
func SetMeta(st *enrich.State, node string, meta *graph.Dict) {
	if st.Meta == nil {
		Raise("the state has no meta_data")
	}
	st.Meta.Set(node, meta)
}
