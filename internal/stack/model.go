package stack

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

// UnitID names a unit: its path from the root of the stack, with slashes, or its
// id in a manifest. It is no module path.
type UnitID string

// Unit is a root module with its plan.
type Unit struct {
	ID UnitID
	// Dir is the folder of the unit, or "".
	Dir string
	// Plan is the output of "terraform show -json". It is nil for a unit that
	// could not be planned or has no plan; Problem then says why.
	Plan    *graph.Dict
	Problem string
	// Graph is the output of "terraform graph" after dot.Read. If it is nil, the
	// graph is made from the plan; see [GraphFromPlan].
	Graph *graph.Dict
	// CodePath is the folder with the Terraform code, or "", and Source what
	// source.Read found there, or nil. The code makes links more exact: the plan
	// does not have locals and dynamic blocks.
	CodePath string
	Source   *graph.Dict
	// Deps are the units that this one depends on, as declared.
	Deps []UnitID
	// MockCreds says whether the plan was made with placeholder credentials.
	MockCreds bool

	trace *configuration
}

// Stack is a set of units and what connects them.
type Stack struct {
	// Units are in the order of their IDs.
	Units []*Unit
	// Wires say what feeds the inputs of the units. The first that knows an
	// input decides.
	Wires []Wires
	// Warnings are messages for people from loading.
	Warnings []string

	close func() error
}

// Close removes temporary files. The code of units that were planned by
// [PlanTerragrunt] is among them, so call it when the diagram is done.
func (s *Stack) Close() error {
	if s.close == nil {
		return nil
	}
	return s.close()
}

// Unit returns a unit by its ID, or nil.
func (s *Stack) Unit(id UnitID) *Unit {
	i := slices.IndexFunc(s.Units, func(u *Unit) bool { return u.ID == id })
	if i < 0 {
		return nil
	}
	return s.Units[i]
}

func (s *Stack) warn(format string, args ...any) {
	s.Warnings = append(s.Warnings, fmt.Sprintf(format, args...))
}

// Input is something in a unit that has its value from outside: a variable of
// the root module, or an output of a terraform_remote_state data source.
type Input struct {
	// Variable is the name of the variable, or "".
	Variable string
	// RemoteState is the address of the data source, such as
	// data.terraform_remote_state.network, or "". Then Path starts with the name
	// of the output.
	RemoteState string
	// Path is the part that is used; the whole if it is empty.
	Path hclexpr.Path
}

func (in Input) String() string {
	if in.RemoteState != "" {
		return in.RemoteState + ".outputs" + in.Path.String()
	}
	return "var." + in.Variable + in.Path.String()
}

// Origin is where a wire is written.
type Origin struct {
	Source string // "terragrunt", "terraform_remote_state" or "manual"
	File   string
	Line   int // from 1, or 0 if unknown
}

func (o Origin) String() string {
	text := o.Source
	if o.File != "" {
		text += " " + o.File
	}
	if o.Line > 0 {
		text += fmt.Sprintf(":%d", o.Line)
	}
	return text
}

// Wire says that an input of one unit is fed by an output of another.
type Wire struct {
	To   UnitID
	Var  Input
	From UnitID
	// Output is the name of the output, and Path the part of it. Output is "" if
	// it is only known that the other unit takes part; Reason then says more.
	Output string
	Path   hclexpr.Path
	Reason string
	// Assumed is set if the output's name follows from that of the input, so that
	// there may be no such output.
	Assumed bool
	Origin  Origin
}

func (w Wire) String() string {
	from := "output." + w.Output + w.Path.String()
	if w.Output == "" {
		from = "?"
	}
	return fmt.Sprintf("%s %s <- %s %s", w.To, w.Var, w.From, from)
}

// Wires is a source of wires: hop two of a link.
type Wires interface {
	// Feed returns what feeds an input of a unit. known is false if this source
	// has nothing to say about the input. An input that is known and has no wires
	// has a value that comes from no other unit.
	Feed(unit UnitID, in Input) (wires []Wire, known bool)
}

// Precision says how much is known about a connection.
type Precision uint8

// The levels of precision, the finest first.
const (
	// ResourceToResource is a link between two resources: all hops are known.
	ResourceToResource Precision = iota
	// ResourceToUnit is a link from a resource to another unit: it uses an output
	// that cannot be traced to a resource.
	ResourceToUnit
	// UnitToUnit is a link between units: only the dependency is declared.
	UnitToUnit
)

func (p Precision) String() string {
	switch p {
	case ResourceToResource:
		return "resource -> resource"
	case ResourceToUnit:
		return "resource -> unit"
	case UnitToUnit:
		return "unit -> unit"
	}
	return "unknown"
}

// End is one end of a connection.
type End struct {
	Unit UnitID
	// Resource is the address of the resource block, without any index, or "" for
	// the unit as a whole.
	Resource string
	// Key is the index of the instance, if the code names one, else NoKey: then
	// all instances of the block are meant.
	Key graph.InstanceKey
}

func (e End) String() string {
	if e.Resource == "" {
		return string(e.Unit)
	}
	return string(e.Unit) + ": " + e.Resource + e.Key.String()
}

// Connection says that something in one unit depends on something in another.
type Connection struct {
	Precision Precision
	// From is what depends, To what it depends on.
	From, To End
	// Attributes are the attributes and blocks of the resource with the
	// reference, sorted.
	Attributes []string
	// Chain has the wires between the two, from the dependent on. There are
	// several if a unit in between passes the value on.
	Chain []Wire
	// Reason says why the connection is not more precise.
	Reason string

	// references are what stands behind Attributes, for the merge.
	references []reference
}

// reference is one attribute that takes its value from a resource of another
// unit, with the text that would be there if both were in one root module.
type reference struct {
	place place
	text  string
}

func (c Connection) String() string {
	text := c.From.String() + " -> " + c.To.String()
	if len(c.Attributes) > 0 {
		text += " (" + strings.Join(c.Attributes, ", ") + ")"
	}
	return text
}

var errNoPlan = errors.New("the unit has no plan")
