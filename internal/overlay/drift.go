package overlay

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// DriftID is the ID of the overlay in a [Drift].
const DriftID = "drift"

// DriftKind says how a resource differs between state and configuration.
type DriftKind string

// The kinds.
const (
	// Differs is in both, with other values.
	Differs DriftKind = "differs"
	// OnlyInState is deployed, but not in the configuration.
	OnlyInState DriftKind = "only in state"
	// OnlyInCode is in the configuration, but not deployed.
	OnlyInCode DriftKind = "only in code"
)

// DriftEntry is one resource that differs.
type DriftEntry struct {
	Address string
	Kind    DriftKind
	// Planned is what the plan does about it. It is NoOp for a resource that the
	// plan does not have, and for a difference that Terraform ignores.
	Planned Action
	// StateAddress is set if the state has the resource under an earlier address.
	StateAddress string
	// Attributes are the differences: Before is the state, After the plan.
	Attributes []AttributeChange
	// NotCompared are attributes that hold secrets. The values in a state
	// overlay are hidden already, so whether they differ is not known.
	NotCompared []string
}

// Drift is the difference between a state and the configuration, which is known
// from the plan.
type Drift struct {
	// Overlay has a fact for each entry, and for each change outside Terraform.
	Overlay Overlay
	// Entries are sorted by address.
	Entries []DriftEntry
	// InSync is the number of resources in both without a difference.
	InSync int
	// Outside is what the plan itself reports as changed outside Terraform since
	// the last apply: Before is the prior state, After what the provider found.
	Outside []Change
}

// ReadDrift compares a state, as [ReadState] returns it, with the plan of st,
// which may be from before or after enrichment. The redactor must be the one
// that the state was read with. Without a plan it returns an error.
//
// Values that are only known after apply are not compared, nor are data sources.
func ReadDrift(st *enrich.State, state Overlay, r *redact.Redactor) (Drift, error) {
	list := changes(st)
	if len(list) == 0 {
		return Drift{}, fmt.Errorf("cannot compare %s with the configuration: there is no plan", state.Source)
	}
	deployed := map[string]*graph.Dict{}
	for _, f := range state.Facts {
		attrs := &graph.Dict{}
		for _, row := range f.Rows {
			attrs.Set(row.Label, row.Value)
		}
		deployed[Address(f.Address)] = attrs
	}
	var d Drift
	matched := map[string]bool{}
	for _, rc := range list {
		address, _ := rc.GetStr("address")
		mode, _ := rc.GetStr("mode")
		if key, _ := rc.GetStr("deposed"); mode != "managed" || key != "" {
			continue
		}
		e, found := compare(address, rc, deployed, r)
		if found {
			matched[Address(cmp.Or(e.StateAddress, address))] = true
		}
		switch {
		case e.Kind != "":
			d.Entries = append(d.Entries, e)
		case found:
			d.InSync++
		}
	}
	for _, f := range state.Facts {
		if a := Address(f.Address); !matched[a] {
			matched[a] = true
			d.Entries = append(d.Entries, DriftEntry{Address: f.Address, Kind: OnlyInState})
		}
	}
	slices.SortFunc(d.Entries, func(a, b DriftEntry) int { return cmp.Compare(a.Address, b.Address) })
	for _, rc := range dicts(st.Plan.GetList("resource_drift")) {
		if address, ok := rc.GetStr("address"); ok {
			d.Outside = append(d.Outside, readChange(address, rc, r))
		}
	}
	slices.SortStableFunc(d.Outside, func(a, b Change) int { return cmp.Compare(a.Address, b.Address) })
	d.Overlay = d.overlay(state.Source)
	return d, nil
}

// compare compares one planned resource with the state. The kind is empty if
// they agree, or if the resource is in neither.
func compare(address string, rc *graph.Dict, deployed map[string]*graph.Dict, r *redact.Redactor) (e DriftEntry, found bool) {
	body := rc.GetDict("change")
	e.Address = address
	e.Planned, _ = readAction(body.GetList("actions"))
	have, found := deployed[Address(address)]
	if previous, ok := rc.GetStr("previous_address"); ok && !found {
		if have, found = deployed[Address(previous)]; found {
			e.StateAddress = previous
		}
	}
	gone := e.Planned == Delete || e.Planned == Forget
	switch {
	case gone && found:
		e.Kind = OnlyInState
		return e, found
	case gone:
		return e, found
	case !found:
		e.Kind = OnlyInCode
		return e, found
	}
	want := r.Attributes(asDict(body.Get("after")), body.Get("after_sensitive"))
	// Both are without secrets by now. Nothing is hidden a second time.
	for _, c := range diffAttributes(&redact.Redactor{Show: true}, have, want, body.Get("after_unknown")) {
		// Hidden keys have numbers, which need not mean the same key on both sides.
		if !c.Unknown && !strings.Contains(c.Before+c.After+c.Path, strings.TrimSuffix(redact.Placeholder, ")")) {
			e.Attributes = append(e.Attributes, c)
		}
	}
	for _, key := range unionKeys(have, want) {
		if key != "module" && (hides(have.Get(key)) || hides(want.Get(key))) {
			e.NotCompared = append(e.NotCompared, key)
		}
	}
	if len(e.Attributes) > 0 {
		e.Kind = Differs
	}
	return e, found
}

// hides reports whether part of a value was replaced by the redactor.
func hides(v graph.Value) bool {
	return v != nil && strings.Contains(show(v), redact.Placeholder)
}

func (d Drift) overlay(source string) Overlay {
	o := Overlay{ID: DriftID, Title: "Drift", Source: source}
	at := map[string]int{}
	fact := func(address string) *Fact {
		i, ok := at[address]
		if !ok {
			i = len(o.Facts)
			at[address] = i
			o.Facts = append(o.Facts, Fact{Address: address})
		}
		return &o.Facts[i]
	}
	for _, e := range d.Entries {
		f := fact(e.Address)
		text := map[DriftKind]string{
			Differs:     "state (left) and configuration (right) differ",
			OnlyInState: "in the state, but not in the configuration",
			OnlyInCode:  "in the configuration, but not in the state",
		}[e.Kind]
		f.Rows = append(f.Rows, Row{Label: "Drift", Text: text})
		if e.StateAddress != "" {
			f.Rows = append(f.Rows, Row{Label: "In the state as", Text: e.StateAddress})
		}
		f.Rows = append(f.Rows, changeRows(e.Attributes)...)
		if len(e.NotCompared) > 0 {
			f.Rows = append(f.Rows, Row{Label: "Not compared", Text: strings.Join(e.NotCompared, ", ") + " (hidden)"})
		}
	}
	for _, c := range d.Outside {
		f := fact(c.Address)
		f.Rows = append(f.Rows, Row{Label: "Outside Terraform", Text: c.Action.String() + " since the last apply"})
		f.Rows = append(f.Rows, changeRows(c.Attributes)...)
	}
	slices.SortFunc(o.Facts, func(a, b Fact) int { return cmp.Compare(a.Address, b.Address) })
	return o
}

// Of returns the entries of one kind.
func (d Drift) Of(kind DriftKind) []DriftEntry {
	return slices.DeleteFunc(slices.Clone(d.Entries), func(e DriftEntry) bool { return e.Kind != kind })
}

// Summary is one line about the comparison.
func (d Drift) Summary() string {
	return fmt.Sprintf("%d in sync, %d differ, %d only in the state, %d only in the configuration, %d changed outside Terraform",
		d.InSync, len(d.Of(Differs)), len(d.Of(OnlyInState)), len(d.Of(OnlyInCode)), len(d.Outside))
}

// Marks returns the signs for the nodes of a diagram on which the overlay was
// placed.
func (d Drift) Marks(p Placed) map[string]Mark {
	kinds := map[string]DriftKind{}
	for _, e := range d.Entries {
		kinds[Address(e.Address)] = e.Kind
	}
	marks := map[string]Mark{}
	for node, facts := range p.Nodes {
		found := map[DriftKind]bool{}
		outside := false
		for _, a := range addressesOf(facts) {
			if kind, ok := kinds[a]; ok {
				found[kind] = true
			} else {
				outside = true
			}
		}
		m := Mark{Text: "≠", Tone: ToneDrift, Title: "state and configuration differ"}
		switch {
		case len(found) == 1 && !outside && found[OnlyInCode]:
			m = Mark{Text: "+", Tone: ToneDrift, Title: "not deployed"}
		case len(found) == 1 && !outside && found[OnlyInState]:
			m = Mark{Text: "-", Tone: ToneDrift, Title: "deployed, but not in the configuration"}
		case len(found) == 0:
			m.Title = "changed outside Terraform"
		}
		marks[node] = m
	}
	return marks
}
