package typedrefs

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

type kind uint8

const (
	toResource kind = iota
	toVariable
	toLocal
	toModule
)

type indexKind uint8

const (
	noIndex      indexKind = iota
	literalIndex           // x[0], x["a"]
	ownIndex               // x[each.key], x[count.index]
	splatIndex             // x[*], x.*
	otherIndex             // x[<any other expression>]
)

// ref is one traversal in an expression.
type ref struct {
	kind  kind
	typ   string // of a resource
	data  bool   // it is a data source
	name  string // of the resource, variable, local or module call
	index indexKind
	key   graph.InstanceKey
	path  []string // the attributes after it; for a module the first is the output
	// then is an index after the path that is no attribute name, as in
	// module.net.subnet_ids[0], with thenKey.
	then    indexKind
	thenKey graph.InstanceKey
	// inIndex is set for one inside an index, as the variable in x[var.key]. It
	// says which x, and is nothing that is used itself.
	inIndex bool
	// paired is set if each.* or count.index is in the same expression.
	paired bool
	// planned is set for one from the plan, which does not say what an index is
	// unless it is a literal.
	planned bool
}

func (r ref) same(o ref) bool {
	return r.kind == o.kind && r.typ == o.typ && r.name == o.name && r.data == o.data
}

// scanner reads the expressions in one text of the source.
type scanner struct {
	refs  []ref
	own   bool // each.* or count.index was seen
	depth int  // of indexes
}

// scanTemplate returns the references in a text as the parser gives it: literal
// text with expressions in ${ }.
func scanTemplate(s string) []ref {
	var sc scanner
	sc.template(s)
	return sc.result()
}

// scanExpression is scanTemplate for a text that is an expression as a whole.
func scanExpression(s string) []ref {
	var sc scanner
	sc.expression(s)
	return sc.result()
}

func (sc *scanner) result() []ref {
	for i := range sc.refs {
		sc.refs[i].paired = sc.own
	}
	return sc.refs
}

func (sc *scanner) template(s string) {
	for i := 0; i+1 < len(s); i++ {
		if (s[i] != '$' && s[i] != '%') || s[i+1] != '{' {
			continue
		}
		if i > 0 && s[i-1] == s[i] { // $${ is a literal ${
			i++
			continue
		}
		end := closing(s, i+1)
		sc.expression(s[i+2 : end])
		i = end
	}
}

// closing returns the place of the bracket that closes the one at i, or the end
// of the text.
func closing(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth--; depth == 0 {
				return i
			}
		case '"':
			i = endOfString(s, i)
		}
	}
	return len(s)
}

// endOfString returns the place of the quote that ends the string that starts at
// i. Expressions inside it can have strings of their own.
func endOfString(s string, i int) int {
	for i++; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == '"':
			return i
		case s[i] == '$' && strings.HasPrefix(s[i:], "${") && s[i-1] != '$':
			i = closing(s, i+1)
		}
	}
	return len(s)
}

func (sc *scanner) expression(s string) {
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '"':
			end := endOfString(s, i)
			sc.template(s[min(i+1, len(s)):end])
			i = end + 1
		case c == '$' && strings.HasPrefix(s[i:], "${"): // a template in a list, as the parser writes it
			end := closing(s, i+1)
			sc.expression(s[i+2 : end])
			i = end + 1
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			switch {
			case !isName(r):
				i += size
			case unicode.IsDigit(r) || r == '-':
				i += max(size, len(name(s[i:])))
			default:
				i = sc.traversal(s, i)
			}
		}
	}
}

func isName(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func name(s string) string {
	if i := strings.IndexFunc(s, func(r rune) bool { return !isName(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

// step is one part of a traversal: a name with its index.
type step struct {
	name  string
	index indexKind
	key   graph.InstanceKey
}

var ownKey = regexp.MustCompile(`^\s*(?:each\.key|each\.value|count\.index)\s*$`)

// traversal reads names joined by dots at i and returns the place after them.
func (sc *scanner) traversal(s string, i int) int {
	after := i > 0 && s[i-1] == '.' // of the result of a call or a parenthesis
	var steps []step
	for {
		n := name(s[i:])
		i += len(n)
		at := step{name: n}
		for i < len(s) && (s[i] == '[' || strings.HasPrefix(s[i:], ".*")) {
			kind, key := splatIndex, graph.InstanceKey{}
			if s[i] == '.' {
				i += 2
			} else {
				end := closing(s, i)
				inside := s[min(i+1, end):end]
				kind, key = sc.readIndex(inside)
				i = min(end+1, len(s))
			}
			if at.index == noIndex {
				at.index, at.key = kind, key
			}
		}
		steps = append(steps, at)
		if i+1 >= len(s) || s[i] != '.' || name(s[i+1:]) == "" {
			break
		}
		i++
	}
	if !after {
		sc.add(steps)
	}
	return i
}

func (sc *scanner) readIndex(inside string) (indexKind, graph.InstanceKey) {
	text := strings.TrimSpace(inside)
	if text == "*" {
		return splatIndex, graph.InstanceKey{}
	}
	if a, err := graph.ParseAddress("a.b[" + text + "]"); err == nil && (a.Key.Kind == graph.IntKey || a.Key.Kind == graph.StringKey) {
		if a.Key.Kind != graph.StringKey || !strings.Contains(text, "${") {
			return literalIndex, a.Key
		}
	}
	sc.depth++
	sc.expression(inside)
	sc.depth--
	if ownKey.MatchString(inside) {
		return ownIndex, graph.InstanceKey{}
	}
	return otherIndex, graph.InstanceKey{}
}

func (sc *scanner) add(steps []step) {
	if len(steps) < 2 {
		return
	}
	target := func(kind kind, at int) ref {
		r := ref{kind: kind, name: steps[at].name, inIndex: sc.depth > 0}
		values := kind == toVariable || kind == toLocal
		if !values {
			r.index, r.key = steps[at].index, steps[at].key
		}
		for i, s := range steps[at:] {
			if i > 0 {
				r.path = append(r.path, s.name)
			} else if !values {
				continue
			}
			if s.index == literalIndex && s.key.Kind == graph.StringKey {
				r.path = append(r.path, s.key.Str)
				break
			}
			if s.index != noIndex {
				r.then, r.thenKey = s.index, s.key
				break
			}
		}
		return r
	}
	switch first := steps[0].name; first {
	case "each", "count":
		sc.own = true
	case "var", "local":
		kind := toVariable
		if first == "local" {
			kind = toLocal
		}
		sc.refs = append(sc.refs, target(kind, 1))
	case "module":
		sc.refs = append(sc.refs, target(toModule, 1))
	case "path", "terraform", "tofu", "self", "ephemeral", "provider":
	case "resource", "data":
		if len(steps) > 2 {
			r := target(toResource, 2)
			r.typ, r.data = steps[1].name, first == "data"
			sc.refs = append(sc.refs, r)
		}
	default:
		r := target(toResource, 1)
		r.typ = first
		sc.refs = append(sc.refs, r)
	}
}

// planned returns the references that the plan lists for one expression. Each is
// followed by its prefixes, as in a.b[0].id, a.b[0], a.b, which are no
// references of their own.
func planned(list *graph.List) []ref {
	var sc scanner
	previous := ""
	for _, item := range list.Items {
		text, ok := item.(graph.Str)
		if !ok {
			continue
		}
		s := string(text)
		isPrefix := len(s) < len(previous) && strings.HasPrefix(previous, s) && strings.ContainsRune(".[", rune(previous[len(s)]))
		previous = s
		if !isPrefix {
			sc.expression(s)
		}
	}
	refs := sc.result()
	for i := range refs {
		refs[i].planned = true
	}
	return refs
}
