package stack

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// configuration returns the traced configuration of the unit.
func (u *Unit) configuration() *configuration {
	if u.trace == nil && u.Plan != nil {
		u.trace = newConfiguration(u.Plan, u.Source, u.CodePath)
	}
	return u.trace
}

// Resolution is what [Stack.Resolve] finds.
type Resolution struct {
	// Connections are sorted by what depends, and then by what on.
	Connections []Connection
	// Dropped are references within units, and to the states of others, that could
	// not be followed, so that a connection may be missing, by unit.
	Dropped map[UnitID][]string
}

// Resolve finds the connections between the units. For every pair of units of
// which one depends on the other, as declared or as found, there is at least one
// connection, of the level that the evidence allows.
func (s *Stack) Resolve() Resolution {
	r := resolver{stack: s, byID: map[string]int{}, unfed: map[UnitID][]string{}}
	for _, u := range s.Units {
		if u.Plan == nil {
			continue
		}
		for _, use := range u.configuration().uses() {
			if use.target.kind != toInput {
				continue
			}
			if in := use.target.input; in.RemoteState != "" && !s.knows(u.ID, in) {
				r.unknown(u.ID, in.RemoteState+" is read, and it is not known whose state that is; a mapping file (--stack-map) can say so")
			}
			from := End{Unit: u.ID, Resource: use.resource}
			r.input(from, use.place, u, use.target.input, nil, map[string]bool{})
		}
	}
	r.declared()
	out := Resolution{Connections: r.found, Dropped: map[UnitID][]string{}}
	slices.SortStableFunc(out.Connections, func(a, b Connection) int {
		return cmp.Or(cmp.Compare(a.From.Unit, b.From.Unit), cmp.Compare(a.Precision, b.Precision),
			strings.Compare(a.From.String(), b.From.String()), strings.Compare(a.To.String(), b.To.String()))
	})
	for _, u := range s.Units {
		if u.trace != nil && len(u.trace.dropped)+len(r.unfed[u.ID]) > 0 {
			out.Dropped[u.ID] = append(slices.Clone(u.trace.dropped), r.unfed[u.ID]...)
		}
	}
	return out
}

type resolver struct {
	stack *Stack
	found []Connection
	byID  map[string]int
	unfed map[UnitID][]string // remote states that belong to no unit
}

func (r *resolver) unknown(unit UnitID, text string) {
	if !slices.Contains(r.unfed[unit], text) {
		r.unfed[unit] = append(r.unfed[unit], text)
	}
}

func (r *resolver) add(c Connection, at place, text string) {
	id := fmt.Sprint(c.Precision, "|", c.From, "|", c.To)
	i, ok := r.byID[id]
	if !ok {
		i = len(r.found)
		r.byID[id] = i
		r.found = append(r.found, c)
	}
	if at == nil {
		return
	}
	found := &r.found[i]
	if attribute := at.attribute(); !slices.Contains(found.Attributes, attribute) {
		found.Attributes = append(found.Attributes, attribute)
		slices.Sort(found.Attributes)
	}
	found.references = append(found.references, reference{at, text})
}

// feed asks the sources of wires in turn.
func (s *Stack) feed(unit UnitID, in Input) []Wire {
	for _, w := range s.Wires {
		if wires, known := w.Feed(unit, in); known {
			return wires
		}
	}
	return nil
}

// knows reports whether any source of wires has something to say about an input.
func (s *Stack) knows(unit UnitID, in Input) bool {
	return slices.ContainsFunc(s.Wires, func(w Wires) bool {
		_, known := w.Feed(unit, in)
		return known
	})
}

// input follows an input of a unit to other units. from is the resource where
// it all started, in this unit or one before it in the chain.
func (r *resolver) input(from End, at place, unit *Unit, in Input, chain []Wire, seen map[string]bool) {
	id := string(unit.ID) + "|" + in.String()
	if seen[id] {
		return
	}
	seen[id] = true
	for _, w := range r.stack.feed(unit.ID, in) {
		chain := append(slices.Clone(chain), w)
		partial := func(reason string) {
			if w.From != from.Unit {
				r.add(Connection{Precision: ResourceToUnit, From: from, To: End{Unit: w.From}, Chain: chain, Reason: reason}, at, "")
			}
		}
		producer := r.stack.Unit(w.From)
		switch {
		case w.Output == "":
			partial(w.Reason)
			continue
		case producer == nil:
			partial("the unit is not part of the stack")
			continue
		case producer.Plan == nil:
			partial(cmp.Or(producer.Problem, errNoPlan.Error()))
			continue
		}
		targets, ok := producer.configuration().output(w.Output, w.Path)
		if !ok {
			if !w.Assumed {
				partial(fmt.Sprintf("its plan has no output %q", w.Output))
			}
			continue
		}
		// What cannot be traced does not count if something else can: a reference
		// to a data source next to one to a resource says nothing more.
		traced := false
		var data []string
		for _, t := range targets {
			switch t.kind {
			case toResource:
				traced = true
				to := End{Unit: producer.ID, Resource: t.address, Key: t.key}
				if to.Unit != from.Unit {
					r.add(Connection{Precision: ResourceToResource, From: from, To: to, Chain: chain}, at, t.text)
				}
			case toInput:
				traced = traced || len(r.stack.feed(producer.ID, t.input)) > 0
				r.input(from, at, producer, t.input, chain, seen)
			case toData:
				data = append(data, t.address)
			}
		}
		if !traced {
			reason := fmt.Sprintf("output %q is made of no resource", w.Output)
			if len(data) > 0 {
				reason = fmt.Sprintf("output %q comes from %s", w.Output, strings.Join(data, ", "))
			}
			partial(reason)
		}
	}
}

// declared adds a connection between units for each dependency that no finer
// one shows.
func (r *resolver) declared() {
	shown, passed := map[[2]UnitID]bool{}, map[[2]UnitID]bool{}
	for _, c := range r.found {
		shown[[2]UnitID{c.From.Unit, c.To.Unit}] = true
		for _, w := range c.Chain {
			passed[[2]UnitID{w.To, w.From}] = true
		}
	}
	for _, u := range r.stack.Units {
		for _, d := range u.Deps {
			if shown[[2]UnitID{u.ID, d}] || d == u.ID {
				continue
			}
			reason := "no resource is known to use an output of the unit"
			if u.Plan == nil {
				reason = cmp.Or(u.Problem, errNoPlan.Error())
			} else if passed[[2]UnitID{u.ID, d}] {
				reason = "the outputs that are used only pass on those of other units"
			}
			r.add(Connection{Precision: UnitToUnit, From: End{Unit: u.ID}, To: End{Unit: d}, Reason: reason}, nil, "")
		}
	}
}
