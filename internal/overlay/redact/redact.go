package redact

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Placeholder stands for a hidden value.
const Placeholder = graph.Hidden

// Redactor hides secrets. The zero value is ready for use. Teach it with the
// Learn methods first: what it learns it also finds elsewhere. After that it is
// safe for concurrent use.
type Redactor struct {
	// Show turns hiding off: everything is returned as it is.
	Show bool
	// Strict hides every text except those of the few kinds that [Names] allows. It
	// needs to learn nothing. Show has no effect then.
	Strict *Names

	// known are the spellings of the secrets learnt, the longest first.
	known []string
	// strong are those of them that can be looked for in the keys of maps, too:
	// they are not likely to be a common word. See [telling].
	strong []string
	// whole are secrets too short to look for inside other text.
	whole map[string]bool
	// hides, if set, is told what is hidden for its name or its form, with the name;
	// see [Redactor.Study].
	hides func(name, secret string)
}

const (
	// minPart is the length from which a secret is looked for within other
	// text; a shorter one would hit by accident.
	minPart = 6
	// minWhole is the length from which a value equal to a secret is hidden.
	minWhole = 3
)

// Learn remembers the parts of v that a mask marks. A mask is true, or a dict
// or list with masks for the items, as in Terraform's JSON.
func (r *Redactor) Learn(v, mask graph.Value) {
	if v == nil || mask == nil {
		return
	}
	if mask == graph.Bool(true) {
		r.learnAll(v)
		return
	}
	for key, x := range items(v) {
		r.Learn(x, at(mask, key))
	}
}

func (r *Redactor) learnAll(v graph.Value) {
	if s, ok := v.(graph.Str); ok {
		r.LearnText(string(s))
		return
	}
	for _, x := range items(v) {
		r.learnAll(x)
	}
}

// LearnText remembers a secret.
func (r *Redactor) LearnText(secret string) {
	secret = strings.TrimSpace(secret)
	switch n := len(secret); {
	case n < minWhole:
		return
	case n < minPart:
		if r.whole == nil {
			r.whole = map[string]bool{}
		}
		r.whole[secret] = true
		return
	}
	for _, form := range spellings(secret) {
		r.known = insert(r.known, form)
		if telling(secret) {
			r.strong = insert(r.strong, form)
		}
	}
}

// insert adds a text to a list with the longest first, unless it is there.
func insert(list []string, s string) []string {
	i, there := find(list, s)
	if there {
		return list
	}
	return slices.Insert(list, i, s)
}

func find(list []string, s string) (int, bool) {
	return slices.BinarySearchFunc(list, s, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
}

// spellings returns the ways a secret can be written inside other text.
func spellings(secret string) []string {
	forms := []string{secret, url.QueryEscape(secret), url.PathEscape(secret)}
	if quoted, err := json.Marshal(secret); err == nil {
		forms = append(forms, strings.Trim(string(quoted), `"`))
	}
	forms = append(forms, strings.NewReplacer("\\", "\\\\", `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(secret))
	slices.Sort(forms)
	return slices.Compact(forms)
}

// items ranges over what is in a container, by key or index.
func items(v graph.Value) func(yield func(string, graph.Value) bool) {
	return func(yield func(string, graph.Value) bool) {
		var list []graph.Value
		switch v := v.(type) {
		case *graph.Dict:
			for key, x := range v.All() {
				if !yield(key, x) {
					return
				}
			}
			return
		case *graph.List:
			list = v.Items
		case *graph.Set:
			list = v.Items()
		}
		for i, x := range list {
			if !yield(strconv.Itoa(i), x) {
				return
			}
		}
	}
}

// at is the mask of an item, or nil.
func at(mask graph.Value, key string) graph.Value {
	switch m := mask.(type) {
	case graph.Bool:
		if m {
			return m
		}
	case *graph.Dict:
		return m.Get(key)
	case *graph.List:
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(m.Items) {
			return m.Items[i]
		}
	}
	return nil
}

// anyMarked reports whether a mask marks anything.
func anyMarked(mask graph.Value) bool {
	if mask == graph.Bool(true) {
		return true
	}
	for _, m := range items(mask) {
		if anyMarked(m) {
			return true
		}
	}
	return false
}

// Attributes returns a copy of a resource's attributes without secrets. The
// masks follow the shape of the attributes, as those of a plan or state do.
//
// The keys of attrs itself are names of attributes and stay. In the maps below,
// keys are cleaned as [Redactor.Keys] does it, so every map has as many items as
// before, in the same order.
func (r *Redactor) Attributes(attrs *graph.Dict, masks ...graph.Value) *graph.Dict {
	return r.AttributesOf(attrs, nil, masks...)
}

// AttributesOf is Attributes for one of several values that belong together, such as
// before and after of a change and their masks. A key has the same number in all;
// see [Redactor.Keys].
func (r *Redactor) AttributesOf(attrs *graph.Dict, group []graph.Value, masks ...graph.Value) *graph.Dict {
	out := &graph.Dict{}
	for key, v := range attrs.All() {
		var marks []graph.Value
		for _, m := range masks {
			marks = append(marks, at(m, key))
		}
		r.set(out, key, r.value(key, v, marks, look{group: Below(group, key)}))
	}
	return out
}

// set adds an attribute. In strict mode what cannot be the name of one is hidden.
func (r *Redactor) set(out *graph.Dict, key string, v graph.Value) {
	if r.Strict != nil && !attributeForm.MatchString(key) {
		key = Placeholder
		for n := 2; out.Has(key); n++ {
			key = numbered(n)
		}
	}
	out.Set(key, v)
}

// attributeForm is what a provider can call an attribute.
var attributeForm = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

func numbered(n int) string { return "(sensitive " + strconv.Itoa(n) + ")" }

// Loose is Attributes for attributes of another shape than the masks, such as
// those from the source code: one marked part hides the whole attribute.
func (r *Redactor) Loose(attrs *graph.Dict, masks ...graph.Value) *graph.Dict {
	out := &graph.Dict{}
	for key, v := range attrs.All() {
		var marks []graph.Value
		for _, m := range masks {
			if anyMarked(at(m, key)) {
				marks = append(marks, graph.Bool(true))
			}
		}
		r.set(out, key, r.value(key, v, marks, look{}))
	}
	return out
}

// value returns a copy of a value without secrets. l is for the texts in it, each
// of which is one of its own if v is not from a text.
func (r *Redactor) value(name string, v graph.Value, masks []graph.Value, l look) graph.Value {
	if r.Strict != nil {
		return r.strict(name, v, masks, l)
	}
	if r.Show {
		return graph.DeepCopy(v)
	}
	if v == nil {
		return nil
	}
	if slices.Contains(masks, graph.Value(graph.Bool(true))) || SecretName(name) && couldBeSecret(v) {
		r.report(name, v, l)
		return graph.Str(Placeholder)
	}
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		pair := namesSecret(v)
		names, i := r.keys(name, v, l.group, l), 0
		for key, x := range v.All() {
			if pair && isValueKey(key) && couldBeSecret(x) {
				r.report(key, x, l)
				out.Set(names[i], graph.Str(Placeholder))
			} else {
				out.Set(names[i], r.value(key, x, Below(masks, key), l.at(key)))
			}
			i++
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for i, x := range v.Items {
			if i > 0 && isArgument(v.Items[:i], x) {
				r.report("", x, l)
				out.Append(graph.Str(Placeholder))
				continue
			}
			out.Append(r.value(name, x, Below(masks, strconv.Itoa(i)), l.at(strconv.Itoa(i))))
		}
		return out
	case *graph.Set:
		out := graph.NewSet()
		for _, x := range v.Items() {
			out.Add(r.value(name, x, nil, l))
		}
		return out
	case graph.Str:
		return graph.Str(r.text(string(v), l))
	}
	return v
}

// Keys returns the keys of a map without secrets, in order. name is that of the
// attribute that has the map. If two keys become the same, the later one gets a
// number: (sensitive), (sensitive 2). So no item is lost, and the same map always
// has the same keys.
//
// group has what is in the same place in the other values that belong to this one,
// or in all of them, in an order that is the same for each. The keys of all are
// numbered together, so that a mask fits its value.
func (r *Redactor) Keys(name string, d *graph.Dict, group ...graph.Value) []string {
	return r.keys(name, d, group, look{})
}

func (r *Redactor) keys(name string, d *graph.Dict, group []graph.Value, l look) []string {
	keys := d.Keys()
	if r.Show && r.Strict == nil {
		return keys
	}
	var all []string
	names := map[string]string{} // what each key becomes; itself until it is known
	for _, v := range append(slices.Clone(group), d) {
		if other, ok := v.(*graph.Dict); ok {
			for key := range other.All() {
				if _, ok := names[key]; !ok {
					names[key] = key
					all = append(all, key)
				}
			}
		}
	}
	used, last := map[string]bool{}, map[string]int{}
	taken := func(name string) bool { _, ok := names[name]; return ok || used[name] }
	for _, key := range all {
		clean := r.key(name, key, l)
		if clean == key {
			continue
		}
		own := clean
		for taken(own) {
			last[clean] = max(last[clean], 1) + 1
			own = strings.Replace(clean, Placeholder, numbered(last[clean]), 1)
		}
		names[key], used[own] = own, true
	}
	for i, key := range keys {
		keys[i] = names[key]
	}
	return keys
}

// key hides a secret in the key of a map. A key is more often a name than a value
// is, and a name must stay, so weak secrets, such as "docker", are not looked for
// inside of keys; they are hidden if they are the whole key and no name of an
// attribute.
func (r *Redactor) key(name, key string, l look) string {
	if r.Strict != nil {
		if r.Strict.attribute(name, key) {
			return key
		}
		return Placeholder
	}
	if isMerelyName(key) {
		return key
	}
	if bare := strings.Trim(strings.TrimSpace(key), `"`); r.learnt(bare) && !telling(bare) {
		if common(strings.ToLower(bare)) || isWord(bare) || attributeName.MatchString(bare) && !freeForm.MatchString(snake(name)) {
			return key
		}
		return Placeholder
	}
	strong := Redactor{known: r.strong, strong: r.strong, hides: r.hides}
	clean := strong.text(key, l)
	if clean != key && !strings.Contains(clean, Placeholder) {
		return Placeholder
	}
	return clean
}

// learnt reports whether a text is a secret as a whole.
func (r *Redactor) learnt(s string) bool {
	_, there := find(r.known, s)
	return there || r.whole[s]
}

// Below returns the items with a key, or an index, of masks or of other values that
// have one.
func Below(values []graph.Value, key string) []graph.Value {
	var out []graph.Value
	for _, m := range values {
		if x := at(m, key); x != nil {
			out = append(out, x)
		}
	}
	return out
}

// couldBeSecret is false for what is no secret whatever its name: nothing, a
// switch, a reference to another resource, an ARN.
func couldBeSecret(v graph.Value) bool {
	switch v := v.(type) {
	case nil, graph.Bool:
		return false
	case graph.Str:
		s := strings.Trim(strings.TrimSpace(string(v)), `"`)
		return s != "" && s != "[]" && s != "{}" && s != "null" && !reference.MatchString(s) && !arn.MatchString(s)
	case *graph.Dict, *graph.List, *graph.Set:
		for _, x := range items(v) {
			if couldBeSecret(x) {
				return true
			}
		}
		return false
	}
	return true
}

var (
	// reference is an expression without any text of its own.
	reference = regexp.MustCompile(`^\$\{[A-Za-z0-9_.\-\[\]*]+\}$`)
	arn       = regexp.MustCompile(`^arn:[a-z0-9-]+:[a-z0-9-]+:[a-z0-9-]*:[0-9]*:[^\s]*$`)
)

// namesSecret recognises {name: DB_PASSWORD, value: x}, the form of environment
// variables in container definitions and of many settings.
func namesSecret(d *graph.Dict) bool {
	for key, v := range d.All() {
		switch snake(key) {
		case "name", "key", "variable", "parameter_name":
			if s, ok := v.(graph.Str); ok && SecretName(string(s)) {
				return true
			}
		}
	}
	return false
}

func isValueKey(key string) bool {
	k := snake(key)
	return k == "value" || k == "string_value" || k == "parameter_value" || k == "default"
}

// isArgument reports whether an item of a list is the value of an option before it
// that takes a secret: ["server", "--password", "x"], ["mysql", "-p", "x"].
func isArgument(before []graph.Value, item graph.Value) bool {
	v, isText := item.(graph.Str)
	option, _ := before[len(before)-1].(graph.Str)
	if !isText || !strings.HasPrefix(string(option), "-") || strings.HasPrefix(string(v), "-") || noSecret(string(v)) {
		return false
	}
	if option == "-p" {
		return slices.ContainsFunc(before, func(x graph.Value) bool {
			program, _ := x.(graph.Str)
			return passwordClient(string(program))
		})
	}
	return !strings.ContainsAny(string(option), "= ") && SecretName(strings.TrimLeft(string(option), "-"))
}
