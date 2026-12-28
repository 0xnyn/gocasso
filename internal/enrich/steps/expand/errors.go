package expand

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// NodeLimitError is what check_node_budget raises: the copies about to be made
// would take the graph over Options.MaxNodes. No copy has been made yet.
type NodeLimitError struct {
	Total *big.Int // nodes the graph would have
	Limit int
	// Largest are up to five resources with the most copies, largest first.
	Largest []PlannedCopies
}

// PlannedCopies is the number of copies a resource would get.
type PlannedCopies struct {
	Resource string
	Count    *big.Int
}

func (e *NodeLimitError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "making count and for_each copies would make the diagram %s nodes, "+
		"over the limit of %d (GOCASSO_MAX_NODES); the largest counts:", e.Total, e.Limit)
	for _, p := range e.Largest {
		fmt.Fprintf(&b, "\n    %s: %s", p.Resource, p.Count)
	}
	return b.String()
}

// checkNodeBudget is check_node_budget.
func checkNodeBudget(planned []PlannedCopies, nodes, limit int) error {
	total := big.NewInt(int64(nodes))
	for _, p := range planned {
		total.Add(total, p.Count)
	}
	if limit <= 0 || total.Cmp(big.NewInt(int64(limit))) <= 0 {
		return nil
	}
	largest := slices.Clone(planned)
	slices.SortStableFunc(largest, func(a, b PlannedCopies) int { return b.Count.Cmp(a.Count) })
	return &NodeLimitError{Total: total, Limit: limit, Largest: largest[:min(5, len(largest))]}
}

// CrashError stands for a Python exception that the reference does not expect.
// Its pipeline catches it, reports "Unexpected error while enriching the
// resource graph" and stops, so here it is an error that ends the run.
type CrashError struct {
	Exception string // the Python class: KeyError, AttributeError, ValueError...
	Detail    string
}

func (e *CrashError) Error() string {
	return fmt.Sprintf("the resource graph has a shape this step cannot handle: %s: %s", e.Exception, e.Detail)
}

func keyError(key string) error {
	return &CrashError{Exception: "KeyError", Detail: graph.PyRepr(graph.Str(key))}
}

// noAttribute is the error of calling a dict's method on something else.
func noAttribute(v graph.Value, method string) error {
	kind := "object"
	switch v.(type) {
	case nil:
		kind = "NoneType"
	case graph.Bool:
		kind = "bool"
	case graph.Int, *graph.BigInt:
		kind = "int"
	case graph.Float:
		kind = "float"
	case graph.Str:
		kind = "str"
	case *graph.List:
		kind = "list"
	case *graph.Set:
		kind = "set"
	}
	return &CrashError{
		Exception: "AttributeError",
		Detail:    fmt.Sprintf("'%s' object has no attribute '%s'", kind, method),
	}
}

// asDict is v where the reference calls v.get, so v has to be a dict.
func asDict(v graph.Value) (*graph.Dict, error) {
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, noAttribute(v, "get")
	}
	return d, nil
}

// itemDict is d[key].get: the key has to be there and hold a dict.
func itemDict(d *graph.Dict, key string) (*graph.Dict, error) {
	v, ok := d.Lookup(key)
	if !ok {
		return nil, keyError(key)
	}
	return asDict(v)
}

// itemDictOrEmpty is d.get(key, {}).get: a missing key reads as empty, but one
// that holds something else than a dict is still an error.
func itemDictOrEmpty(d *graph.Dict, key string) (*graph.Dict, error) {
	v, ok := d.Lookup(key)
	if !ok {
		return nil, nil
	}
	return asDict(v)
}
