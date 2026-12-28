package overlay

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// veil ties a state of strict mode to what it was made with and from.
type veil struct {
	strict   *Strict
	original *enrich.State
}

func (v veil) Original() *enrich.State { return v.original }

// StrictOf returns what a state of strict mode was made with, and the state with all
// values that it was made from; for any other state nil and the state itself.
func StrictOf(st *enrich.State) (*Strict, *enrich.State) {
	if v, ok := st.Veil.(veil); ok {
		return v.strict, v.original
	}
	return nil, st
}

// Changes returns the changes of a plan, read with the strict redactor, with the
// names that resources have in strict mode.
func (s *Strict) Changes(d PlanDiff) PlanDiff {
	out := PlanDiff{Changes: s.changes(d.Changes)}
	out.finish()
	return out
}

func (s *Strict) changes(list []Change) []Change {
	out := slices.Clone(list)
	for i := range out {
		c := &out[i]
		c.Address = s.Address(c.Address)
		if c.PreviousAddress != "" {
			c.PreviousAddress = s.Address(c.PreviousAddress)
		}
		if s.words(graph.Str(strings.ReplaceAll(c.Reason, " ", "_"))) == graph.Value(hidden) {
			c.Reason = ""
		}
		for _, a := range strings.Split(c.Actions, ", ") {
			if s.words(graph.Str(a)) == graph.Value(hidden) {
				c.Actions = ""
			}
		}
	}
	return out
}

// Drift does the same with a comparison with the state.
func (s *Strict) Drift(d Drift) Drift {
	d.Entries = slices.Clone(d.Entries)
	for i := range d.Entries {
		e := &d.Entries[i]
		e.Address = s.Address(e.Address)
		if e.StateAddress != "" {
			e.StateAddress = s.Address(e.StateAddress)
		}
	}
	slices.SortFunc(d.Entries, func(a, b DriftEntry) int { return cmp.Compare(a.Address, b.Address) })
	d.Outside = s.changes(d.Outside)
	d.Overlay = d.overlay(d.Overlay.Source)
	return d
}

// Costs does the same with costs. What the price of a part is called says what the
// part is, so only the amounts for each resource are left.
func (s *Strict) Costs(c Costs) Costs {
	c.Items = slices.Clone(c.Items)
	for i := range c.Items {
		c.Items[i].Address = s.Address(c.Items[i].Address)
	}
	slices.SortFunc(c.Items, func(a, b CostItem) int { return cmp.Compare(a.Address, b.Address) })
	c.Overlay = s.Overlay(c.Overlay)
	return c
}

// ruleID is the name of a check: CKV_AWS_20, AVD-AWS-0086, aws-s3-enable-encryption.
var ruleID = regexp.MustCompile(`^(?:CKV2?_[A-Z]{2,8}_[0-9]{1,4}|(?:AVD-)?[A-Z]{2,6}-[0-9]{1,5})$`)

// Overlay does the same with facts that were read with the strict redactor.
func (s *Strict) Overlay(o Overlay) Overlay {
	rows := func(list []Row) []Row {
		var out []Row
		for _, r := range list {
			if o.ID == CostID && r.Label == redact.Placeholder {
				continue
			}
			if strings.HasPrefix(o.ID, FindingsID) {
				if !ruleID.MatchString(r.Label) {
					r.Label, r.Link = redact.Placeholder, ""
				}
				r.Text = redact.Placeholder
			}
			out = append(out, r)
		}
		return out
	}
	facts := make([]Fact, len(o.Facts))
	for i, f := range o.Facts {
		f.Address, f.Rows = s.Address(f.Address), rows(f.Rows)
		facts[i] = f
	}
	slices.SortStableFunc(facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Address, b.Address), cmp.Compare(a.Match, b.Match))
	})
	o.Facts, o.Loose = facts, rows(o.Loose)
	return o
}
