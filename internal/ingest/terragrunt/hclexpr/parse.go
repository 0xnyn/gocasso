package hclexpr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// maxDepth is how deep expressions may nest.
const maxDepth = 200

// StepKind says what a [Step] is.
type StepKind uint8

// The kinds of step.
const (
	// Name is an attribute or a map key: .a or ["a"].
	Name StepKind = iota
	// Index is a number: [0].
	Index
	// Every is a splat, or an index that is only known when the expression is
	// evaluated: [*], [each.key]. It stands for any entry.
	Every
)

// Step is one step into a value.
type Step struct {
	Kind StepKind
	Name string
	// Key is set for a name that was written as an index: ["a"].
	Key   bool
	Index int
}

// Attr returns the step to an attribute.
func Attr(name string) Step { return Step{Name: name} }

func (s Step) String() string {
	switch s.Kind {
	case Name:
		if s.Key {
			return "[" + strconv.Quote(s.Name) + "]"
		}
		return "." + s.Name
	case Index:
		return "[" + strconv.Itoa(s.Index) + "]"
	case Every:
		return "[*]"
	}
	return ""
}

// Path is a way into a value. The empty path is the whole value.
type Path []Step

func (p Path) String() string {
	var b strings.Builder
	for _, s := range p {
		b.WriteString(s.String())
	}
	return b.String()
}

// Join returns the path of q inside p. It shares no memory with either.
func (p Path) Join(q Path) Path {
	return append(append(make(Path, 0, len(p)+len(q)), p...), q...)
}

// Names returns the first n steps if all of them are names, else nil.
func (p Path) Names(n int) []string {
	if len(p) < n {
		return nil
	}
	names := make([]string, n)
	for i := range names {
		if p[i].Kind != Name {
			return nil
		}
		names[i] = p[i].Name
	}
	return names
}

// Ref is a reference: var.a.b[0] has the root "var".
type Ref struct {
	Root string
	Path Path
	// Written is how many steps of the path the expression itself has. The rest
	// was asked for; see [Expr.Select].
	Written int
}

func (r Ref) String() string { return r.Root + r.Path.String() }

type kind uint8

const (
	literal   kind = iota // a constant; text holds a string or bare word
	reference             // ref; parts are the expressions in its indexes
	object                // parts are key, value, key, value...
	tuple                 // parts are the items
	call                  // text is the function, parts the arguments
	choice                // parts are condition, then, else
	loop                  // [for ...] or {for ...}; see parseFor
	access                // ref.Path into parts[0]
	mixture               // anything else that uses its parts: operators, templates
)

// Expr is a parsed expression.
type Expr struct {
	kind  kind
	text  string
	ref   Ref
	parts []*Expr

	// Of a loop. parts are the collection, the result, and then the key of the
	// result and the condition, if any.
	keyName, valueName string
	isMap              bool
	// word is set for a literal that was a bare name. As a key that is its name.
	word bool
}

// Text returns the value of an expression that is a constant string.
func (e *Expr) Text() (string, bool) { return e.text, e != nil && e.kind == literal && !e.word }

// Call returns the name and arguments of a function call.
func (e *Expr) Call() (name string, args []*Expr, ok bool) {
	if e == nil || e.kind != call {
		return "", nil, false
	}
	return e.text, e.parts, true
}

// Parts returns the pieces of a template or operation, in order, or nil.
func (e *Expr) Parts() []*Expr {
	if e == nil || e.kind != mixture || e.text != templateMark {
		return nil
	}
	return e.parts
}

// Reference returns the reference if the expression is nothing else.
func (e *Expr) Reference() (Ref, bool) {
	if e == nil || e.kind != reference {
		return Ref{}, false
	}
	return e.ref, true
}

const templateMark = "template"

// FromValue parses a value as package pyhcl2 returns it. nil is a constant.
func FromValue(v graph.Value) (*Expr, error) {
	return fromValue(v, 0)
}

func fromValue(v graph.Value, depth int) (*Expr, error) {
	if depth > maxDepth {
		return nil, errDepth
	}
	switch v := v.(type) {
	case graph.Str:
		p := parser{in: string(v), depth: depth}
		return p.template(0)
	case *graph.List:
		e := &Expr{kind: tuple}
		for _, item := range v.Items {
			x, err := fromValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			e.parts = append(e.parts, x)
		}
		return e, nil
	case *graph.Dict:
		e := &Expr{kind: object}
		for name, item := range v.All() {
			key, err := fromValue(graph.Str(name), depth+1)
			if err != nil {
				return nil, err
			}
			x, err := fromValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			e.parts = append(e.parts, key, x)
		}
		return e, nil
	default:
		return &Expr{kind: literal, word: true}, nil
	}
}

// Parse parses the text of an expression, without ${ } around it.
func Parse(text string) (*Expr, error) {
	p := parser{in: text}
	e, err := p.expression()
	if err != nil {
		return nil, err
	}
	if p.space(); p.pos < len(p.in) {
		return nil, p.fail("unexpected text")
	}
	return e, nil
}

// ParseRef parses a reference as Terraform lists it in a plan.
func ParseRef(text string) (Ref, bool) {
	e, err := Parse(text)
	if err != nil {
		return Ref{}, false
	}
	return e.Reference()
}

var errDepth = errors.New("the expression is nested too deeply")

type parser struct {
	in    string
	pos   int
	depth int
}

func (p *parser) fail(reason string) error {
	return fmt.Errorf("expression %.60q: %s at offset %d", p.in, reason, p.pos)
}

func (p *parser) rest() string { return p.in[p.pos:] }

func (p *parser) space() {
	p.pos = len(p.in) - len(strings.TrimLeft(p.rest(), " \t\r\n"))
}

// accept takes a token, after spaces.
func (p *parser) accept(token string) bool {
	p.space()
	if !strings.HasPrefix(p.rest(), token) {
		return false
	}
	p.pos += len(token)
	return true
}

func (p *parser) expect(token string) error {
	if !p.accept(token) {
		return p.fail("expected " + token)
	}
	return nil
}

// keyword takes a word that is not the start of a longer one.
func (p *parser) keyword(word string) bool {
	p.space()
	if name(p.rest()) != word {
		return false
	}
	p.pos += len(word)
	return true
}

func isNameRune(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}

// name returns the identifier at the start of a text, or "".
func name(s string) string {
	first, _ := utf8.DecodeRuneInString(s)
	if s == "" || first == '-' || unicode.IsDigit(first) || !isNameRune(first) {
		return ""
	}
	if i := strings.IndexFunc(s, func(r rune) bool { return !isNameRune(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

// template reads text with expressions in ${ } and directives in %{ }. quote is
// the quote that ends it, or 0 for the end of the text.
func (p *parser) template(quote byte) (*Expr, error) {
	quoted := quote != 0
	if p.depth++; p.depth > maxDepth {
		return nil, errDepth
	}
	defer func() { p.depth-- }()
	var parts []*Expr
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, &Expr{kind: literal, text: text.String()})
			text.Reset()
		}
	}
	directives := false
	for {
		rest := p.rest()
		switch {
		case rest == "" && quoted:
			return nil, p.fail("a string that does not end")
		case rest == "", quoted && rest[0] == quote:
			if quoted {
				p.pos++
			}
			flush()
			if len(parts) == 0 {
				return &Expr{kind: literal}, nil
			}
			if len(parts) == 1 && !directives {
				return parts[0], nil
			}
			return &Expr{kind: mixture, text: templateMark, parts: parts}, nil
		case strings.HasPrefix(rest, "$${"), strings.HasPrefix(rest, "%%{"):
			text.WriteString(rest[1:3])
			p.pos += 3
		case strings.HasPrefix(rest, "${"):
			flush()
			p.pos += 2
			p.accept("~")
			e, err := p.expression()
			if err != nil {
				return nil, err
			}
			p.accept("~")
			if err := p.expect("}"); err != nil {
				return nil, err
			}
			parts = append(parts, e)
		case strings.HasPrefix(rest, "%{"):
			flush()
			directives = true
			p.pos += 2
			e, err := p.directive()
			if err != nil {
				return nil, err
			}
			if e != nil {
				parts = append(parts, e)
			}
		case quoted && rest[0] == '\\' && len(rest) > 1:
			// What the escape stands for does not matter for a reference, but a
			// key or path with one should not be taken for another.
			switch rest[1] {
			case 'n':
				text.WriteByte('\n')
			case 't':
				text.WriteByte('\t')
			case 'r':
				text.WriteByte('\r')
			case '"', '\'', '\\':
				text.WriteByte(rest[1])
			default:
				text.WriteString(rest[:2])
			}
			p.pos += 2
		default:
			text.WriteByte(rest[0])
			p.pos++
		}
	}
}

// directive reads what follows "%{", with the "}". Names that a "for" makes are
// not followed; the collection is, as a whole.
func (p *parser) directive() (*Expr, error) {
	p.accept("~")
	var e *Expr
	var err error
	switch {
	case p.keyword("if"):
		e, err = p.expression()
	case p.keyword("for"):
		for {
			p.space()
			n := name(p.rest())
			if n == "" {
				return nil, p.fail("expected a name")
			}
			p.pos += len(n)
			if !p.accept(",") {
				break
			}
		}
		if !p.keyword("in") {
			return nil, p.fail("expected in")
		}
		e, err = p.expression()
	case p.keyword("else"), p.keyword("endif"), p.keyword("endfor"):
	default:
		return nil, p.fail("unknown directive")
	}
	if err != nil {
		return nil, err
	}
	p.accept("~")
	return e, p.expect("}")
}

func operators() []string {
	return []string{"==", "!=", "<=", ">=", "&&", "||", "+", "-", "*", "/", "%", "<", ">"}
}

// expression reads an expression. The order of operators does not matter here.
func (p *parser) expression() (*Expr, error) {
	if p.depth++; p.depth > maxDepth {
		return nil, errDepth
	}
	defer func() { p.depth-- }()
	first, err := p.operand()
	if err != nil {
		return nil, err
	}
	parts := []*Expr{first}
operands:
	for {
		p.space()
		for _, op := range operators() {
			// "=>" ends the key of a for expression.
			if strings.HasPrefix(p.rest(), op) {
				p.pos += len(op)
				x, err := p.operand()
				if err != nil {
					return nil, err
				}
				parts = append(parts, x)
				continue operands
			}
		}
		break
	}
	e := first
	if len(parts) > 1 {
		e = &Expr{kind: mixture, parts: parts}
	}
	if !p.accept("?") {
		return e, nil
	}
	yes, err := p.expression()
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	no, err := p.expression()
	if err != nil {
		return nil, err
	}
	return &Expr{kind: choice, parts: []*Expr{e, yes, no}}, nil
}

func (p *parser) operand() (*Expr, error) {
	p.space()
	for p.accept("!") || p.accept("-") {
		p.space()
	}
	rest := p.rest()
	if rest == "" {
		return nil, p.fail("expected an expression")
	}
	switch c := rest[0]; {
	case c == '"', c == '\'':
		// HCL has no single quotes, but python-hcl2 4 printed lists of strings as
		// Python does, and tfdata.json files from then are still replayed.
		p.pos++
		e, err := p.template(c)
		if err != nil {
			return nil, err
		}
		return p.steps(e)
	case c == '(':
		p.pos++
		e, err := p.expression()
		if err != nil {
			return nil, err
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		if e.kind == literal && e.word { // (name) is no key called name
			e = &Expr{kind: mixture}
		}
		return p.steps(e)
	case c == '[':
		p.pos++
		e, err := p.tuple()
		if err != nil {
			return nil, err
		}
		return p.steps(e)
	case c == '{':
		p.pos++
		e, err := p.object()
		if err != nil {
			return nil, err
		}
		return p.steps(e)
	case c >= '0' && c <= '9' || c == '.':
		end := strings.IndexFunc(rest, func(r rune) bool {
			return !unicode.IsDigit(r) && !unicode.IsLetter(r) && r != '.'
		})
		if end < 0 {
			end = len(rest)
		}
		// 1e-5 and 1e+5
		if end < len(rest) && (rest[end-1] == 'e' || rest[end-1] == 'E') && (rest[end] == '-' || rest[end] == '+') {
			for end++; end < len(rest) && rest[end] >= '0' && rest[end] <= '9'; end++ {
			}
		}
		if end == 0 {
			return nil, p.fail("expected a number")
		}
		p.pos += end
		return &Expr{kind: literal, text: rest[:end], word: true}, nil
	}
	n := name(rest)
	if n == "" {
		return nil, p.fail("unexpected character")
	}
	p.pos += len(n)
	// Functions of a provider: provider::name::function.
	for strings.HasPrefix(p.rest(), "::") {
		next := name(p.in[p.pos+2:])
		n += "::" + next
		p.pos += 2 + len(next)
	}
	if strings.HasPrefix(p.rest(), "(") {
		p.pos++
		args, err := p.list(")")
		if err != nil {
			return nil, err
		}
		return p.steps(&Expr{kind: call, text: n, parts: args})
	}
	if next := p.rest(); !strings.HasPrefix(next, ".") && !strings.HasPrefix(next, "[") {
		return &Expr{kind: literal, text: n, word: true}, nil
	}
	return p.steps(&Expr{kind: reference, ref: Ref{Root: n}})
}

// list reads expressions with commas between them up to the end token. A
// trailing "..." of a call is taken too.
func (p *parser) list(end string) ([]*Expr, error) {
	var items []*Expr
	for !p.accept(end) {
		e, err := p.expression()
		if err != nil {
			return nil, err
		}
		if p.accept("...") {
			// f(list...): the arguments are the entries.
			e = &Expr{kind: access, ref: Ref{Path: Path{{Kind: Every}}}, parts: []*Expr{e}}
		}
		items = append(items, e)
		if !p.accept(",") {
			if err := p.expect(end); err != nil {
				return nil, err
			}
			break
		}
	}
	return items, nil
}

func (p *parser) tuple() (*Expr, error) {
	if p.keyword("for") {
		return p.parseFor("]")
	}
	items, err := p.list("]")
	return &Expr{kind: tuple, parts: items}, err
}

func (p *parser) object() (*Expr, error) {
	if start := p.pos; p.keyword("for") {
		// "for" can also be a key.
		if p.space(); !strings.HasPrefix(p.rest(), "=") && !strings.HasPrefix(p.rest(), ":") {
			return p.parseFor("}")
		}
		p.pos = start
	}
	e := &Expr{kind: object}
	for !p.accept("}") {
		key, err := p.operand()
		if err != nil {
			return nil, err
		}
		if !p.accept("=") {
			if err := p.expect(":"); err != nil {
				return nil, err
			}
		}
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		if key.kind == literal && key.word {
			key = &Expr{kind: literal, text: key.text}
		}
		e.parts = append(e.parts, key, value)
		p.accept(",")
	}
	return e, nil
}

// parseFor reads what follows "for", with the end token.
func (p *parser) parseFor(end string) (*Expr, error) {
	e := &Expr{kind: loop, isMap: end == "}"}
	p.space()
	e.valueName = name(p.rest())
	p.pos += len(e.valueName)
	if p.accept(",") {
		p.space()
		e.keyName, e.valueName = e.valueName, name(p.rest())
		p.pos += len(e.valueName)
	}
	if e.valueName == "" || !p.keyword("in") {
		return nil, p.fail("a for expression that is not understood")
	}
	collection, err := p.expression()
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	result, err := p.expression()
	if err != nil {
		return nil, err
	}
	var more []*Expr
	if e.isMap {
		if err := p.expect("=>"); err != nil {
			return nil, err
		}
		more = append(more, result)
		if result, err = p.expression(); err != nil {
			return nil, err
		}
		if p.accept("...") {
			// Each value is a list of the results.
			result = &Expr{kind: tuple, parts: []*Expr{result}}
		}
	}
	if p.keyword("if") {
		condition, err := p.expression()
		if err != nil {
			return nil, err
		}
		more = append(more, condition)
	}
	e.parts = append([]*Expr{collection, result}, more...)
	return e, p.expect(end)
}

// steps reads the attributes and indexes after an expression.
func (p *parser) steps(e *Expr) (*Expr, error) {
	var path Path
	var inside []*Expr
	for {
		rest := p.rest()
		switch {
		case strings.HasPrefix(rest, ".*"):
			path = append(path, Step{Kind: Every})
			p.pos += 2
			continue
		case strings.HasPrefix(rest, "...") || !strings.HasPrefix(rest, ".") && !strings.HasPrefix(rest, "["):
		case rest[0] == '.':
			digits := len(rest[1:]) - len(strings.TrimLeft(rest[1:], "0123456789"))
			if digits > 0 { // the old x.0
				n, err := strconv.Atoi(rest[1 : 1+digits])
				if err != nil {
					return nil, p.fail("a bad index")
				}
				path = append(path, Step{Kind: Index, Index: n})
				p.pos += 1 + digits
				continue
			}
			n := name(rest[1:])
			if n == "" {
				return nil, p.fail("expected an attribute")
			}
			path = append(path, Attr(n))
			p.pos += 1 + len(n)
			continue
		default:
			p.pos++
			step, x, err := p.index()
			if err != nil {
				return nil, err
			}
			path = append(path, step)
			if x != nil {
				inside = append(inside, x)
			}
			continue
		}
		break
	}
	if len(path) == 0 {
		return e, nil
	}
	if e.kind == reference {
		e.ref.Path, e.ref.Written, e.parts = path, len(path), inside
		return e, nil
	}
	return &Expr{kind: access, ref: Ref{Path: path}, parts: append([]*Expr{e}, inside...)}, nil
}

// index reads what follows "[". The expression is returned if it is not a
// constant.
func (p *parser) index() (Step, *Expr, error) {
	if p.accept("*") {
		return Step{Kind: Every}, nil, p.expect("]")
	}
	e, err := p.expression()
	if err != nil {
		return Step{}, nil, err
	}
	if err := p.expect("]"); err != nil {
		return Step{}, nil, err
	}
	if text, ok := e.Text(); ok {
		return Step{Name: text, Key: true}, nil, nil
	}
	if e.kind == literal {
		if n, err := strconv.Atoi(e.text); err == nil {
			return Step{Kind: Index, Index: n}, nil, nil
		}
	}
	return Step{Kind: Every}, e, nil
}
