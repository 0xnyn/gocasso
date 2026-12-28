package redact

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// strict is [Redactor.value] in strict mode: a copy of a value in which every text is
// hidden that is not of the kinds in structural.go or a reference. Numbers and
// switches stay, unless Terraform marks them.
func (r *Redactor) strict(name string, v graph.Value, masks []graph.Value, l look) graph.Value {
	if v == nil {
		return nil
	}
	if slices.Contains(masks, graph.Value(graph.Bool(true))) {
		return graph.Str(Placeholder)
	}
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		names, i := r.keys(name, v, l.group, l), 0
		for key, x := range v.All() {
			below := key
			if names[i] != key {
				below = "" // what is below a key that nobody knows is of no known kind
			}
			out.Set(names[i], r.strict(below, x, Below(masks, key), l.at(key)))
			i++
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for i, x := range v.Items {
			out.Append(r.strict(name, x, Below(masks, strconv.Itoa(i)), l.at(strconv.Itoa(i))))
		}
		return out
	case *graph.Set:
		out := graph.NewSet()
		for _, x := range v.Items() {
			out.Add(r.strict(name, x, nil, l))
		}
		return out
	case graph.Str:
		return graph.Str(r.Strict.text(name, string(v)))
	case graph.Bool, graph.Int, graph.Float, *graph.BigInt:
		return v
	}
	return graph.Str(Placeholder)
}

// attribute reports whether a key in a nested block is the name of an attribute. In
// maps that the user fills, such as tags, none is.
func (n *Names) attribute(parent, key string) bool {
	return n.attributes[key] && !freeForm.MatchString(snake(parent))
}

// text is the value of an attribute as it may be seen.
func (n *Names) text(name, s string) string {
	bare := strings.Trim(strings.TrimSpace(s), `"`)
	switch {
	case bare == "" || strings.EqualFold(bare, "true") || strings.EqualFold(bare, "false") || bare == "null":
		return s
	case structural(name, bare), name == "module" && (bare == "main" || n.names[bare]):
		return s
	case n.explained[bare] != "":
		return n.Address(n.explained[bare])
	}
	if inner, ok := strings.CutPrefix(bare, "${"); ok && strings.HasSuffix(inner, "}") {
		if ref, whole := n.reference(inner[:len(inner)-1]); whole {
			return "${" + ref + "}"
		}
	}
	if ref, whole := n.reference(bare); whole {
		return ref
	}
	return Placeholder + n.references(s)
}

// path is a word in code that can be a reference.
var path = regexp.MustCompile(`[A-Za-z_][\w-]*(?:\.[\w*-]+|\[(?:"(?:[^"\\]|\\.)*"|[\w.*-]+)\])+`)

// references lists what the expressions in a text refer to, for people and for a
// replay of a dump: " ${aws_vpc.main.id} ${var.name}".
func (n *Names) references(s string) string {
	if !strings.Contains(s, "${") {
		return ""
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, at := range path.FindAllStringIndex(s, -1) {
		if at[0] > 0 && (s[at[0]-1] == '.' || s[at[0]-1] == '-') {
			continue
		}
		if ref, _ := n.reference(s[at[0]:at[1]]); ref != "" && !seen[ref] && strings.Contains(ref, ".") {
			seen[ref] = true
			b.WriteString(" ${" + ref + "}")
		}
	}
	return b.String()
}

var (
	segment = regexp.MustCompile(`^([\w*-]+)((?:\[(?:"(?:[^"\\]|\\.)*"|[\w.*-]+)\])*)`)
	index   = regexp.MustCompile(`\[("(?:[^"\\]|\\.)*"|[\w.*-]+)\]`)
	number  = regexp.MustCompile(`^(?:[0-9]{1,6}|\*)$`)
)

// Reference returns a reference as it stands in code or in the configuration of a
// plan, as far as all its parts are names in the code or attributes.
func (n *Names) Reference(s string) string {
	ref, _ := n.reference(s)
	return ref
}

// reference also reports whether that is all of s. It is "" if s is something else.
func (n *Names) reference(s string) (string, bool) {
	var parts []string
	least := 2 // how many parts name something
	for i := 0; s != ""; i++ {
		m := segment.FindStringSubmatch(s)
		if m == nil {
			break
		}
		name := m[1]
		known := n.names[name]
		switch i {
		case 0:
			root := slices.Contains([]string{"var", "local", "module", "data"}, name)
			if slices.Contains([]string{"each", "count", "path", "self", "terraform"}, name) {
				root, least = true, 1
			}
			if name == "data" {
				least = 3
			}
			known = root || known && strings.Contains(name, "_")
		case 1:
			known = known || least == 1 && slices.Contains([]string{"key", "value", "index", "module", "root", "cwd", "workspace"}, name) || least == 1 && n.attributes[name]
		default:
			known = known || n.attributes[name] || number.MatchString(name)
		}
		if !known {
			break
		}
		parts = append(parts, name+index.ReplaceAllStringFunc(m[2], n.index))
		s = s[len(m[0]):]
		if !strings.HasPrefix(s, ".") || len(s) == 1 {
			break
		}
		s = s[1:]
	}
	if len(parts) < least {
		return "", false
	}
	return strings.Join(parts, "."), s == ""
}

// index is [..] without what somebody made up.
func (n *Names) index(s string) string {
	inner := s[1 : len(s)-1]
	switch {
	case number.MatchString(inner), inner == "each.key", inner == "each.value", inner == "count.index":
		return s
	}
	if a, err := graph.ParseAddress("a.b" + s); err == nil {
		return `["` + n.Key(a.Key.Str) + `"]`
	}
	return `["` + n.Key(inner) + `"]`
}

// Address returns the name of a node, or the address of a resource, as it may be
// seen: with placeholders for the keys of instances and for names that are not
// those of the code.
func (n *Names) Address(s string) string {
	if s == "" {
		return s
	}
	a, err := graph.ParseAddress(s)
	if err != nil {
		typ, rest, _ := strings.Cut(s, ".")
		if !n.said(typ) {
			typ, rest = "resource", s
		}
		return typ + "." + n.name(rest)
	}
	for i := range a.Module {
		a.Module[i] = graph.ModuleStep{Name: n.name(a.Module[i].Name), Key: n.instance(a.Module[i].Key)}
	}
	if !n.said(a.Type) {
		a.Type = "resource"
	}
	a.Name, a.Key, a.Echo = n.name(a.Name), n.instance(a.Key), n.instance(a.Echo)
	return a.String()
}

func (n *Names) instance(k graph.InstanceKey) graph.InstanceKey {
	if k.Kind == graph.StringKey || k.Kind == graph.BareKey {
		return graph.InstanceKey{Kind: k.Kind, Str: n.Key(k.Str)}
	}
	return k
}

// name is that of a resource or module.
func (n *Names) name(name string) string {
	if n.said(name) {
		return name
	}
	if n.made[name] == "" {
		p := ""
		for i := len(n.made) + 1; p == "" || n.names[p]; i++ {
			p = "name-" + strconv.Itoa(i)
		}
		n.made[name] = p
	}
	return n.made[name]
}

// said reports whether a name is one of the code, or made of words of such names and
// of gocasso's own, and of a region or zone at its end.
func (n *Names) said(name string) bool {
	if n.names[name] || namePlaceholder.MatchString(name) {
		return true
	}
	words := nonEmpty(wordEnd.Split(strings.ToLower(name), -1))
	if len(words) == 0 {
		return name == ""
	}
	for i, w := range words {
		if isPlace(strings.Join(words[i:], "-")) {
			return true
		}
		if !n.words[w] && (len(w) > 3 || !digits.MatchString(w)) {
			return false
		}
	}
	return true
}

func nonEmpty(words []string) []string {
	return slices.DeleteFunc(words, func(w string) bool { return w == "" })
}

// Label returns a text that gocasso made for people, such as "SQS Queue ×3", without
// the words that are not of names.
func (n *Names) Label(s string) string {
	var out []string
	for _, w := range strings.Fields(s) {
		if n.said(strings.TrimLeft(w, "×")) {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// quotedKey is the key of an instance in any text, also in one that is escaped.
var quotedKey = regexp.MustCompile(`\[(\\*)"((?:[^"\\]|\\+[^"\\]|\\\\)*)(\\*)"\]`)

// Text replaces the keys of instances in a message or an annotation, and nothing
// else.
func (n *Names) Text(s string) string {
	return quotedKey.ReplaceAllStringFunc(s, func(match string) string {
		m := quotedKey.FindStringSubmatch(match)
		key := m[2]
		if a, err := graph.ParseAddress(`a.b["` + key + `"]`); err == nil {
			key = a.Key.Str
		}
		return `[` + m[1] + `"` + n.Key(key) + m[1] + `"]`
	})
}

// Real is the reverse of Text, for what a user or a model copied from the output:
// placeholders that stand for nothing stay.
func (n *Names) Real(s string) string {
	return quotedKey.ReplaceAllStringFunc(s, func(match string) string {
		m := quotedKey.FindStringSubmatch(match)
		key, ok := n.real[m[2]]
		if !ok || key == m[2] {
			return match
		}
		return strings.ReplaceAll(graph.InstanceKey{Kind: graph.StringKey, Str: key}.String(), `"`, m[1]+`"`)
	})
}
