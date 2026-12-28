package overlay

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// PlanID is the ID of the overlay that [ReadPlan] returns.
const PlanID = "plan"

// Action is what a plan does with a resource.
type Action int

// The actions, from the least to the most intrusive.
const (
	NoOp Action = iota
	// Read is a data source that is read during apply.
	Read
	Create
	Update
	// Forget takes a resource out of the state without destroying it.
	Forget
	// Replace deletes and creates, in either order.
	Replace
	Delete
)

// String returns a word for people.
func (a Action) String() string {
	switch a {
	case NoOp:
		return "no change"
	case Read:
		return "read"
	case Create:
		return "create"
	case Update:
		return "update"
	case Forget:
		return "forget"
	case Replace:
		return "replace"
	case Delete:
		return "delete"
	}
	return "no change"
}

// Mark is the sign for a node with this action, like those of terraform plan.
func (a Action) Mark() Mark {
	m := Mark{Title: a.String(), Tone: ToneQuiet}
	switch a {
	case NoOp, Read:
	case Create:
		m.Text, m.Tone = "+", ToneCreate
	case Update:
		m.Text, m.Tone = "~", ToneUpdate
	case Forget:
		m.Text = "."
	case Replace:
		m.Text, m.Tone = "±", ToneReplace
	case Delete:
		m.Text, m.Tone = "-", ToneDelete
	}
	return m
}

// Change is what a plan does with one resource instance.
type Change struct {
	Address string
	Action  Action
	// Actions is the action as the plan writes it, such as "delete, create".
	Actions string
	// Reason is Terraform's, in words, or "".
	Reason string
	// PreviousAddress is set if the resource was moved, ImportID if it is
	// imported.
	PreviousAddress, ImportID string
	// Deposed is the number of left-over objects of earlier replacements that
	// are destroyed too.
	Deposed int
	// Attributes are what differs. A created resource has none here: all its
	// attributes are new, and they are those of the node.
	Attributes []AttributeChange
}

// PlanDiff is what a plan changes.
type PlanDiff struct {
	// Overlay has a fact for every resource in the plan, those without a change
	// included.
	Overlay Overlay
	// Changes are the same for programs, sorted by address.
	Changes []Change
}

// ReadPlan returns the changes in the plan of a state. The state may be one from
// before or after enrichment; a state without a plan, as of a graph file, gives
// an empty result. The redactor must be that of [NewRedactor] for the state.
func ReadPlan(st *enrich.State, r *redact.Redactor) PlanDiff {
	at := map[string]int{}
	var d PlanDiff
	for _, rc := range changes(st) {
		address, ok := rc.GetStr("address")
		if !ok {
			continue
		}
		c := readChange(address, rc, r)
		i, seen := at[address]
		if !seen {
			at[address] = len(d.Changes)
			d.Changes = append(d.Changes, c)
			continue
		}
		// The same address twice: one of them is a deposed object.
		deposed := d.Changes[i].Deposed + c.Deposed
		if d.Changes[i].Deposed > 0 && c.Deposed == 0 {
			d.Changes[i] = c
		}
		d.Changes[i].Deposed = deposed
	}
	d.finish()
	return d
}

// finish sorts the changes and makes the overlay of them.
func (d *PlanDiff) finish() {
	slices.SortFunc(d.Changes, func(a, b Change) int { return cmp.Compare(a.Address, b.Address) })
	d.Overlay = Overlay{ID: PlanID, Title: "Changes", Source: "plan"}
	for _, c := range d.Changes {
		d.Overlay.Facts = append(d.Overlay.Facts, Fact{Address: c.Address, Rows: c.rows()})
	}
}

func readChange(address string, rc *graph.Dict, r *redact.Redactor) Change {
	body := rc.GetDict("change")
	c := Change{Address: address}
	c.Action, c.Actions = readAction(body.GetList("actions"))
	if key, _ := rc.GetStr("deposed"); key != "" {
		c.Deposed = 1
		return c
	}
	reason, _ := rc.GetStr("action_reason")
	c.Reason = strings.ReplaceAll(reason, "_", " ")
	c.PreviousAddress, _ = rc.GetStr("previous_address")
	if id, ok := body.GetDict("importing").GetStr("id"); ok {
		c.ImportID = r.Text(id)
	}
	switch c.Action {
	case NoOp, Read, Create:
		return c
	case Update, Forget, Replace, Delete:
	}
	after, unknown := asDict(body.Get("after")), body.Get("after_unknown")
	if c.Action == Delete || c.Action == Forget {
		after, unknown = nil, nil
	}
	c.Attributes = diffAttributes(r, asDict(body.Get("before")), after, unknown, body.Get("before_sensitive"), body.Get("after_sensitive"))
	var forced []string
	if paths := body.GetList("replace_paths"); paths != nil {
		for _, p := range paths.Items {
			forced = append(forced, replacePath(p))
		}
	}
	for i := range c.Attributes {
		a := &c.Attributes[i]
		a.ForcesReplacement = slices.ContainsFunc(forced, func(p string) bool { return within(a.Path, p) || within(p, a.Path) })
	}
	return c
}

// readAction reads the actions of a change. Unknown ones, of a later version of
// Terraform, count as an update, so that they are not overlooked.
func readAction(list *graph.List) (Action, string) {
	var words []string
	if list != nil {
		for _, v := range list.Items {
			words = append(words, graph.PyStr(v))
		}
	}
	text := strings.Join(words, ", ")
	switch text {
	case "", "no-op":
		return NoOp, text
	case "read":
		return Read, text
	case "create":
		return Create, text
	case "delete":
		return Delete, text
	case "forget":
		return Forget, text
	case "delete, create", "create, delete", "create, forget", "forget, create":
		return Replace, text
	}
	return Update, text
}

// replacePath turns ["ingress", 0, "port"] into ingress[0].port.
func replacePath(v graph.Value) string {
	l, ok := v.(*graph.List)
	if !ok {
		return graph.PyStr(v)
	}
	path := ""
	for i, part := range l.Items {
		switch p := part.(type) {
		case graph.Int:
			path += "[" + strconv.Itoa(int(p)) + "]"
		default:
			if i == 0 {
				path = graph.PyStr(p)
			} else {
				path += step(graph.PyStr(p))
			}
		}
	}
	return path
}

// within reports whether a path is another or leads further into it.
func within(path, outer string) bool {
	rest, ok := strings.CutPrefix(path, outer)
	return ok && outer != "" && (rest == "" || rest[0] == '.' || rest[0] == '[')
}

func (c Change) rows() []Row {
	text := c.Action.String()
	if c.Action == Replace {
		text += " (" + strings.ReplaceAll(c.Actions, ", ", ", then ") + ")"
	}
	rows := []Row{{Label: "Action", Text: text}}
	add := func(label, text string) {
		if text != "" {
			rows = append(rows, Row{Label: label, Text: text})
		}
	}
	add("Reason", c.Reason)
	add("Moved from", c.PreviousAddress)
	add("Imported as", c.ImportID)
	if c.Deposed > 0 {
		add("Left over", fmt.Sprintf("%d deposed object(s) of an earlier replacement will be destroyed", c.Deposed))
	}
	return append(rows, changeRows(c.Attributes)...)
}

// effective is the action for the sign on a node.
func (c Change) effective() Action {
	if c.Action == NoOp && c.Deposed > 0 {
		return Update
	}
	return c.Action
}

// Counts returns the number of resources for each action that occurs.
func (d PlanDiff) Counts() map[Action]int {
	n := map[Action]int{}
	for _, c := range d.Changes {
		n[c.Action]++
	}
	return n
}

// Summary is one line: "2 to create, 1 to delete, 3 unchanged". Unlike
// Terraform's own line it counts a replacement once, as such.
func (d PlanDiff) Summary() string {
	n := d.Counts()
	var parts []string
	for _, a := range []Action{Create, Update, Replace, Delete, Forget, Read} {
		if n[a] > 0 {
			parts = append(parts, fmt.Sprintf("%d to %s", n[a], a))
		}
	}
	if n[NoOp] > 0 {
		parts = append(parts, fmt.Sprintf("%d unchanged", n[NoOp]))
	}
	deposed := 0
	for _, c := range d.Changes {
		deposed += c.Deposed
	}
	if deposed > 0 {
		parts = append(parts, fmt.Sprintf("%d left-over object(s) to delete", deposed))
	}
	if len(parts) == 0 {
		return "no resources in the plan"
	}
	return strings.Join(parts, ", ")
}

// NodeAction is what a plan does with the resources that a node shows.
type NodeAction struct {
	// Action is that of all of them. If they differ it is Update: something in
	// the node changes, but the node is neither new nor gone.
	Action Action
	// Mixed is set if they differ.
	Mixed bool
	// Counts has the resources of the node by action. One that stays, but has
	// left-over objects to be destroyed, counts as an Update.
	Counts map[Action]int
}

// Mark is the sign for the node.
func (n NodeAction) Mark() Mark {
	m := n.Action.Mark()
	if n.Mixed {
		var parts []string
		for _, a := range []Action{Create, Update, Replace, Delete, Forget, Read, NoOp} {
			if n.Counts[a] > 0 {
				parts = append(parts, fmt.Sprintf("%s: %d", a, n.Counts[a]))
			}
		}
		m.Title = strings.Join(parts, ", ")
	}
	return m
}

// PlacedPlan is a plan on a diagram.
type PlacedPlan struct {
	Placed
	// Actions has every drawn node that stands for a resource in the plan.
	Actions map[string]NodeAction
	// NotDrawn are the changes that no node shows, those without an effect left
	// out: resources of a hidden type, and those that enrichment dropped or
	// whose block is no longer in the code.
	NotDrawn []Change
}

// Marks returns the signs for the nodes.
func (p PlacedPlan) Marks() map[string]Mark {
	marks := map[string]Mark{}
	for node, a := range p.Actions {
		marks[node] = a.Mark()
	}
	return marks
}

// Place puts the changes on the nodes of a diagram. The index should be that of
// [NewPlanIndex]: with one of [NewIndex], deleted resources are not found.
func (d PlanDiff) Place(x *Index) PlacedPlan {
	p := PlacedPlan{Placed: x.Place(d.Overlay), Actions: map[string]NodeAction{}}
	byAddress := map[string]Change{}
	for _, c := range d.Changes {
		byAddress[c.Address] = c
		// Address takes off what is not Terraform's, such as a doubled key.
		byAddress[Address(c.Address)] = c
	}
	for node, facts := range p.Nodes {
		n := NodeAction{Counts: map[Action]int{}}
		for _, a := range addressesOf(facts) {
			n.Counts[byAddress[a].effective()]++
		}
		n.Mixed = len(n.Counts) > 1
		n.Action = Update
		for a := range n.Counts {
			if !n.Mixed {
				n.Action = a
			}
		}
		if n.Mixed && n.Counts[NoOp]+n.Counts[Read] == len(addressesOf(facts)) {
			n.Action = Read
		}
		p.Actions[node] = n
	}
	for _, c := range d.Changes {
		if (c.Action != NoOp && c.Action != Read || c.Deposed > 0) && len(x.Nodes(Address(c.Address))) == 0 {
			p.NotDrawn = append(p.NotDrawn, c)
		}
	}
	return p
}

// NewPlanIndex is [NewIndex] with the resources that the plan deletes. They have
// a node like all others, but no attributes, so NewIndex takes such a node for
// one that was added to the diagram.
func NewPlanIndex(st *enrich.State, drawn []string) *Index {
	have := map[string]bool{}
	for _, key := range st.OriginalMeta.Keys() {
		have[Address(key)] = true
	}
	var extra []string
	for _, rc := range changes(st) {
		address, ok := rc.GetStr("address")
		if mode, _ := rc.GetStr("mode"); !ok || mode != "managed" || have[Address(address)] {
			continue
		}
		have[Address(address)] = true
		for _, node := range st.NodeList.Slice() {
			if Address(node) == Address(address) {
				extra = append(extra, node)
				break
			}
		}
	}
	if len(extra) == 0 {
		return NewIndex(st, drawn)
	}
	with := *st
	with.OriginalMeta = &graph.Dict{}
	for key, v := range st.OriginalMeta.All() {
		with.OriginalMeta.Set(key, v)
	}
	for _, node := range extra {
		with.OriginalMeta.Set(node, &graph.Dict{})
	}
	return NewIndex(&with, drawn)
}

// DrawableChanges returns the resource changes of a plan without those whose
// block is gone from the code. They are deleted or forgotten, and Terraform's
// graph, which is one of the code, does not have them; package build refuses
// such a plan. Give it this list instead, as State.PlannedResources; State.Plan
// keeps all, so that [ReadPlan] still reports them.
func DrawableChanges(plan *graph.Dict) *graph.List {
	list := plan.GetList("resource_changes")
	if list == nil {
		return nil
	}
	root := plan.GetDict("configuration").GetDict("root_module")
	out := graph.NewList()
	for _, v := range list.Items {
		rc := asDict(v)
		address, _ := rc.GetStr("address")
		action, _ := readAction(rc.GetDict("change").GetList("actions"))
		if (action == Delete || action == Forget) && removed(root, rc, address) {
			continue
		}
		out.Append(v)
	}
	return out
}

// removed reports whether the block of a resource is not in the configuration.
func removed(module, rc *graph.Dict, address string) bool {
	if module == nil {
		reason, _ := rc.GetStr("action_reason")
		return reason == "delete_because_no_resource_config" || reason == "delete_because_no_module"
	}
	a, err := graph.ParseAddress(address)
	if err != nil {
		return false
	}
	for _, m := range a.Module {
		if module = module.GetDict("module_calls").GetDict(m.Name).GetDict("module"); module == nil {
			return true
		}
	}
	want := graph.Address{Mode: a.Mode, Type: a.Type, Name: a.Name}.String()
	return !slices.ContainsFunc(dicts(module.GetList("resources")), func(r *graph.Dict) bool {
		have, _ := r.GetStr("address")
		return have == want
	})
}
