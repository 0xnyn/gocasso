package overlay

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// AttributeChange is one attribute, or one part of it, that differs. Secrets in
// it are hidden.
type AttributeChange struct {
	// Path leads to the part: tags.team, ingress[0].from_port.
	Path string
	// Before and After are values as JSON; "null" if there is none.
	Before, After string
	// Unknown is set if After is only known after apply.
	Unknown bool
	// Hidden is set if both sides are secrets, so that the texts are equal
	// although the values are not.
	Hidden bool
	// ForcesReplacement is set if Terraform names this as a reason to replace
	// the resource.
	ForcesReplacement bool
}

const unknownText = "(known after apply)"

// Text is the change for people.
func (c AttributeChange) Text() string {
	text := c.Before + " → " + c.After
	if c.ForcesReplacement {
		text += " (forces replacement)"
	}
	return text
}

func changeRows(list []AttributeChange) []Row {
	var rows []Row
	for _, c := range list {
		rows = append(rows, Row{Label: c.Path, Text: c.Text()})
	}
	return rows
}

// side is one version of a value: as it is, for comparing, and without secrets,
// for showing. Both have the same shape, but for what is hidden as a whole. The
// keys of a map can differ, but not their order.
type side struct{ raw, clean graph.Value }

// at is the item with a key of the raw version. name is the key to show, "" if
// there is no such item.
func (s side) at(key string) (item side, name string) {
	raw, clean := asDict(s.raw), asDict(s.clean)
	i := slices.Index(raw.Keys(), key)
	if i < 0 || i >= clean.Len() {
		return side{}, ""
	}
	name = clean.Keys()[i]
	return side{raw.Get(key), clean.Get(name)}, name
}

func (s side) item(i int) side {
	return side{s.raw.(*graph.List).Items[i], s.clean.(*graph.List).Items[i]}
}

// diffAttributes compares two versions of a resource's attributes. unknown marks
// what is only known after apply in the second. The masks mark secrets; each
// counts for both versions.
//
// "module" is left out: package build sets it in the plan's attributes.
func diffAttributes(r *redact.Redactor, before, after *graph.Dict, unknown graph.Value, masks ...graph.Value) []AttributeChange {
	group := append([]graph.Value{before, after, unknown}, masks...)
	b := side{before, r.AttributesOf(before, group, masks...)}
	a := side{after, r.AttributesOf(after, group, masks...)}
	var out []AttributeChange
	for _, key := range unionKeys(before, after, asDict(unknown)) {
		if key == "module" {
			continue
		}
		u := asDict(unknown).Get(key)
		if anyTrue(u) && (after.Get(key) == nil || graph.PyEqual(after.Get(key), u)) {
			// Package build puts the marks in place of what is missing.
			u = graph.Bool(true)
		}
		was, shown := b.at(key)
		is, now := a.at(key)
		if shown = cmp.Or(shown, now); shown == "" { // only known after apply
			one := &graph.Dict{}
			one.Set(key, graph.Bool(true))
			shown = r.Attributes(one).Keys()[0]
		}
		diffValue(r, shown, key, was, is, u, &out)
	}
	return out
}

// diffValue compares what is at a path. name is that of the attribute it is in.
func diffValue(r *redact.Redactor, path, name string, b, a side, unknown graph.Value, out *[]AttributeChange) {
	if unknown == graph.Bool(true) {
		*out = append(*out, AttributeChange{Path: path, Before: show(b.clean), After: unknownText, Unknown: true})
		return
	}
	if !anyTrue(unknown) && graph.PyEqual(b.raw, a.raw) {
		return
	}
	if isDict(b.raw) && isDict(a.raw) && isDict(b.clean) && isDict(a.clean) {
		for _, key := range unionKeys(asDict(b.raw), asDict(a.raw), asDict(unknown)) {
			was, shown := b.at(key)
			is, now := a.at(key)
			if shown = cmp.Or(shown, now); shown == "" { // only known after apply
				one := &graph.Dict{}
				one.Set(key, nil)
				shown = r.Keys(name, one, b.raw, a.raw, unknown)[0]
			}
			diffValue(r, path+step(shown), key, was, is, asDict(unknown).Get(key), out)
		}
		return
	}
	if n := length(b.raw); n >= 0 && n == length(a.raw) && n == length(b.clean) && n == length(a.clean) {
		marks, _ := unknown.(*graph.List)
		for i := range n {
			var u graph.Value
			if marks != nil && i < len(marks.Items) {
				u = marks.Items[i]
			}
			diffValue(r, path+"["+strconv.Itoa(i)+"]", name, b.item(i), a.item(i), u, out)
		}
		return
	}
	if graph.PyEqual(b.raw, a.raw) {
		return // the unknown part is in neither version
	}
	c := AttributeChange{Path: path, Before: show(b.clean), After: show(a.clean)}
	c.Hidden = c.Before == c.After
	*out = append(*out, c)
}

func isDict(v graph.Value) bool { _, ok := v.(*graph.Dict); return ok }

// length is that of a list, or -1.
func length(v graph.Value) int {
	if l, ok := v.(*graph.List); ok {
		return len(l.Items)
	}
	return -1
}

func unionKeys(dicts ...*graph.Dict) []string {
	var keys []string
	for _, d := range dicts {
		keys = append(keys, d.Keys()...)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// anyTrue reports whether a mask of a plan marks anything.
func anyTrue(mask graph.Value) bool {
	switch m := mask.(type) {
	case graph.Bool:
		return bool(m)
	case *graph.Dict:
		for _, v := range m.All() {
			if anyTrue(v) {
				return true
			}
		}
	case *graph.List:
		return slices.ContainsFunc(m.Items, anyTrue)
	}
	return false
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// step is a key as the next part of a path.
func step(key string) string {
	if plainKey.MatchString(key) {
		return "." + key
	}
	return "[" + strconv.Quote(key) + "]"
}

func show(v graph.Value) string {
	if v == graph.Str(redact.Placeholder) {
		return redact.Placeholder
	}
	return string(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true}))
}
