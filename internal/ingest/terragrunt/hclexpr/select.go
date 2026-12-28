package hclexpr

import "slices"

// scope holds the names that the for expressions around an expression make.
type scope struct {
	name       string
	collection *Expr // whose entries the name stands for; nil for a key
	around     *scope
	outer      *scope // where collection is evaluated
	used       *bool
}

func (s *scope) find(name string) *scope {
	for ; s != nil; s = s.around {
		if s.name == name {
			return s
		}
	}
	return nil
}

// Refs returns all references in the expression, each once.
func (e *Expr) Refs() []Ref { return e.Select(nil, nil) }

// Select returns the references that the part of the expression at a path comes
// from, each once. The path goes on in a reference: for "local.x" and the path
// ".a" that is "local.x.a". What decides between values, such as a condition or
// an index, counts as well.
//
// v may be nil.
func (e *Expr) Select(path Path, v *Visitor) []Ref {
	if v == nil {
		v = &Visitor{}
	}
	var out []Ref
	s := selection{call: v.Call, add: func(r Ref) {
		if v.Ref != nil && v.Ref(r) {
			return
		}
		if !slices.ContainsFunc(out, func(o Ref) bool { return o.Root == r.Root && slices.Equal(o.Path, r.Path) }) {
			out = append(out, r)
		}
	}}
	s.walk(e, path, nil)
	return out
}

// Visitor sees what [Expr.Select] comes across. If a function returns true, it
// has dealt with that itself, and Select leaves it out.
type Visitor struct {
	// Ref is called for each reference.
	Ref func(Ref) bool
	// Call is called for each function call, with the path into its result.
	Call func(name string, args []*Expr, path Path) bool
}

type selection struct {
	add  func(Ref)
	call func(name string, args []*Expr, path Path) bool
}

// all adds the references in several expressions, as wholes.
func (s selection) all(parts []*Expr, names *scope) {
	for _, p := range parts {
		s.walk(p, nil, names)
	}
}

func (s selection) walk(e *Expr, path Path, names *scope) {
	if e == nil {
		return
	}
	switch e.kind {
	case literal:
		// A bare word can be the name of a for expression.
		if e.word {
			s.bound(e.text, path, names)
		}
	case reference:
		s.all(e.parts, names)
		if !s.bound(e.ref.Root, e.ref.Path.Join(path), names) {
			s.add(Ref{Root: e.ref.Root, Path: e.ref.Path.Join(path), Written: len(e.ref.Path)})
		}
	case object:
		s.object(e, path, names)
	case tuple:
		s.tuple(e, path, names)
	case call:
		if s.call == nil || !s.call(e.text, e.parts, path) {
			s.function(e, path, names)
		}
	case choice:
		s.walk(e.parts[0], nil, names)
		s.walk(e.parts[1], path, names)
		s.walk(e.parts[2], path, names)
	case loop:
		s.loop(e, path, names)
	case access:
		s.walk(e.parts[0], e.ref.Path.Join(path), names)
		s.all(e.parts[1:], names)
	case mixture:
		s.all(e.parts, names)
	}
}

// bound deals with a name that a for expression made.
func (s selection) bound(name string, path Path, names *scope) bool {
	at := names.find(name)
	if at == nil {
		return false
	}
	if at.collection != nil {
		*at.used = true
		s.walk(at.collection, Path{{Kind: Every}}.Join(path), at.outer)
	}
	return true
}

func (s selection) object(e *Expr, path Path, names *scope) {
	if len(path) == 0 {
		s.all(e.parts, names)
		return
	}
	for i := 0; i+1 < len(e.parts); i += 2 {
		key, value := e.parts[i], e.parts[i+1]
		text, constant := key.Text()
		if path[0].Kind == Name && constant && text != path[0].Name {
			continue
		}
		if !constant {
			s.walk(key, nil, names)
		}
		s.walk(value, path[1:], names)
	}
}

func (s selection) tuple(e *Expr, path Path, names *scope) {
	switch {
	case len(path) == 0:
		s.all(e.parts, names)
	case path[0].Kind == Index && !slices.ContainsFunc(e.parts, func(p *Expr) bool { return p.kind == access }):
		if i := path[0].Index; i >= 0 && i < len(e.parts) {
			s.walk(e.parts[i], path[1:], names)
		}
	default:
		rest := path[1:]
		if path[0].Kind == Name {
			rest = path // the attribute of every item, as in the old splat
		}
		for _, p := range e.parts {
			s.walk(p, rest, names)
		}
	}
}

func (s selection) loop(e *Expr, path Path, names *scope) {
	used := false
	inner := &scope{name: e.valueName, collection: e.parts[0], around: names, outer: names, used: &used}
	if e.keyName != "" {
		inner = &scope{name: e.keyName, around: inner}
	}
	if len(path) > 0 {
		path = path[1:]
	}
	s.walk(e.parts[1], path, inner)
	s.all(e.parts[2:], inner)
	if !used {
		// Only its keys or its length matter; which entries there are.
		s.walk(e.parts[0], nil, names)
	}
}

func (s selection) function(e *Expr, path Path, names *scope) {
	if len(path) == 0 {
		s.all(e.parts, names)
		return
	}
	entry := func(rest Path) Path { return Path{{Kind: Every}}.Join(rest) }
	switch e.text {
	case "merge":
		s.merge(e, path, names)
	case "try", "coalesce", "tomap", "tolist", "toset", "tostring", "tonumber", "tobool", "nonsensitive", "sensitive",
		"coalescelist", "issensitive", "defaults":
		for _, p := range e.parts {
			s.walk(p, path, names)
		}
	case "concat", "compact", "distinct", "sort", "reverse", "setunion", "slice", "values":
		for _, p := range e.parts {
			s.walk(p, entry(path[1:]), names)
		}
	case "one":
		for _, p := range e.parts {
			s.walk(p, entry(path), names)
		}
	case "lookup", "element":
		if len(e.parts) < 2 {
			s.all(e.parts, names)
			return
		}
		step := Step{Kind: Every}
		if key, ok := e.parts[1].Text(); ok && e.text == "lookup" {
			step = Step{Name: key, Key: true}
		}
		s.walk(e.parts[0], Path{step}.Join(path), names)
		s.walk(e.parts[1], nil, names)
		for _, p := range e.parts[2:] {
			s.walk(p, path, names)
		}
	default:
		s.all(e.parts, names)
	}
}

// merge goes from the last argument to the first, since later ones win, and
// stops at the one that certainly has the key.
func (s selection) merge(e *Expr, path Path, names *scope) {
	for _, p := range slices.Backward(e.parts) {
		s.walk(p, path, names)
		if path[0].Kind == Name && p.has(path[0].Name) {
			return
		}
	}
}

// has reports whether an expression is an object literal with the key.
func (e *Expr) has(key string) bool {
	if e.kind == call && e.text == "merge" {
		return slices.ContainsFunc(e.parts, func(p *Expr) bool { return p.has(key) })
	}
	if e.kind != object {
		return false
	}
	for i := 0; i < len(e.parts); i += 2 {
		if text, ok := e.parts[i].Text(); ok && text == key {
			return true
		}
	}
	return false
}

// Keys returns the names that the object certainly or possibly has, as far as
// they are written out, in order. open lists the expressions that can add more
// or that cannot be looked into: references, calls, and keys that are computed.
func (e *Expr) Keys() (keys []string, open []*Expr) {
	switch {
	case e == nil:
	case e.kind == object:
		for i := 0; i+1 < len(e.parts); i += 2 {
			if text, ok := e.parts[i].Text(); ok {
				if !slices.Contains(keys, text) {
					keys = append(keys, text)
				}
			} else {
				open = append(open, e.parts[i])
			}
		}
	case e.kind == call && (e.text == "merge" || e.text == "try" || e.text == "coalesce" || e.text == "tomap"),
		e.kind == choice:
		parts := e.parts
		if e.kind == choice {
			parts = parts[1:]
		}
		for _, p := range parts {
			more, rest := p.Keys()
			for _, k := range more {
				if !slices.Contains(keys, k) {
					keys = append(keys, k)
				}
			}
			open = append(open, rest...)
		}
	case e.kind == literal: // null
	default:
		open = append(open, e)
	}
	return keys, open
}
