package enrich

import "github.com/0xnyn/gocasso/internal/graph"

// Selection says which instances of a resource a reference is to.
type Selection uint8

// The selections.
const (
	// SelectAll is the whole resource: x[*], or x in a for expression.
	SelectAll Selection = iota
	// SelectKey is the instance with [TypedReference].Key.
	SelectKey
	// SelectPaired is the instance that goes with [TypedReference].Key, as in
	// element(x[*].id, count.index): that one, or counted round if there are
	// fewer.
	SelectPaired
	// SelectUnknown is one that cannot be told without evaluating an expression.
	SelectUnknown
)

// TypedReference is a reference from a resource instance to a resource, read
// from the configuration in the plan and the syntax of the source, and followed
// through variables, locals and module outputs. It is what the correction of
// KW-197 uses in place of a search in text.
type TypedReference struct {
	// Module is the module instance of the target. Known says for each step
	// whether its key is; if not, any instance of the module may be meant.
	Module []graph.ModuleStep
	Known  []bool
	// Type and Name are those of the target, a managed resource or, with Data, a
	// data source.
	Type, Name string
	Data       bool
	Select     Selection
	Key        graph.InstanceKey // with SelectKey and SelectPaired
	// Attribute is the top-level attribute or block with the reference, and Via
	// the variables, locals and outputs between it and the target.
	Attribute string
	Via       []string
}

// InModule reports whether an address is in the module instance of a reference.
func (r TypedReference) InModule(a graph.Address) bool {
	if len(a.Module) != len(r.Module) {
		return false
	}
	for i, step := range a.Module {
		if step.Name != r.Module[i].Name || r.Known[i] && step.Key.String() != r.Module[i].Key.String() {
			return false
		}
	}
	return true
}

// SetReferences keeps the references of each node for later steps. They are not
// to be changed afterwards.
func (s *State) SetReferences(refs map[string][]TypedReference) { s.corrections.references = refs }

// References returns what [State.SetReferences] was given, or nil.
func (s *State) References() map[string][]TypedReference { return s.corrections.references }
