package graph

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrNotLiteral means that a text is not a Python literal, or one that has no
// [Value].
var ErrNotLiteral = errors.New("not a Python literal")

// LiteralEval is ast.literal_eval for a text: it reads the literals that repr()
// writes and whatever else Python accepts in their place. Everything that makes
// Python raise is an [ErrNotLiteral].
//
// A tuple becomes a list; isTuple tells whether the outermost value was one. A
// dict key that is not a string becomes the text of its str(). Bytes, complex
// numbers, "..." and \N{...} escapes, which Python accepts, are errors here,
// since they have no [Value].
func LiteralEval(text string) (v Value, isTuple bool, err error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, false, ErrNotLiteral
	}
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimLeft(text, " \t"))
	p := &literalParser{in: text}
	if !p.startLine() {
		return nil, false, p.fail("unexpected indent")
	}
	v, err = p.items("", false)
	if err != nil {
		return nil, false, err
	}
	_, isTuple = v.(tuple)
	return plain(v), isTuple, nil
}

// tuple marks a list that is a tuple, while parsing goes on.
type tuple struct {
	*List
	hashable bool
	repr     string
}

func newTuple(items []Value) tuple {
	t := tuple{List: NewList(), hashable: true}
	var texts []string
	for _, x := range items {
		t.Append(plain(x))
		t.hashable = t.hashable && hashable(x)
		texts = append(texts, keyText(x))
	}
	t.repr = "(" + strings.Join(texts, ", ")
	if len(items) == 1 {
		t.repr += ","
	}
	t.repr += ")"
	return t
}

// keyText is repr(v), also for a tuple.
func keyText(v Value) string {
	if t, ok := v.(tuple); ok {
		return t.repr
	}
	return PyRepr(v)
}

// plain turns a tuple into a list.
func plain(v Value) Value {
	if t, ok := v.(tuple); ok {
		return t.List
	}
	return v
}

func hashable(v Value) bool {
	switch v := v.(type) {
	case *List, *Dict, *Set:
		return false
	case tuple:
		return v.hashable
	default:
		return true
	}
}

// literalParser is a recursive-descent parser. depth counts open brackets:
// inside them, line breaks are white space.
type literalParser struct {
	in     string
	pos    int
	depth  int
	signed bool // the last value read had a sign, which allows no second one
}

func (p *literalParser) fail(reason string) error {
	return fmt.Errorf("%w: %s at byte %d", ErrNotLiteral, reason, p.pos)
}

func (p *literalParser) peek() byte {
	if p.pos < len(p.in) {
		return p.in[p.pos]
	}
	return 0
}

// startLine skips empty and comment lines from the start of a line on, and
// reports whether what follows starts its line too, as an expression must. White
// space at the end of the text counts as something that does not.
func (p *literalParser) startLine() bool {
	for indent := false; ; {
		switch c := p.peek(); {
		case c == ' ' || c == '\t':
			indent = true
			p.pos++
		case c == '\f':
			indent = false
			p.pos++
		case p.joinsLine():
			p.pos += 2
		case c == '#' || c == '\n':
			p.space()
			if p.peek() != '\n' {
				return p.pos == len(p.in)
			}
			p.pos++
			indent = false
		default:
			return !indent
		}
	}
}

// joinsLine reports whether there is a backslash at the end of a line that is
// not the last.
func (p *literalParser) joinsLine() bool {
	return strings.HasPrefix(p.in[p.pos:], "\\\n") && p.pos+2 < len(p.in)
}

// space skips white space, comments and joined lines.
func (p *literalParser) space() {
	for p.pos < len(p.in) {
		switch c := p.in[p.pos]; {
		case c == ' ' || c == '\t' || c == '\f' || c == '\n' && p.depth > 0:
			p.pos++
		case p.joinsLine():
			p.pos += 2
		case c == '#':
			for p.pos < len(p.in) && p.in[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

func (p *literalParser) accept(token string) bool {
	p.space()
	if strings.HasPrefix(p.in[p.pos:], token) {
		p.pos += len(token)
		return true
	}
	return false
}

// acceptEnd skips the closing bracket if it is next; "" stands for the end of
// the text, before which there may be empty lines.
func (p *literalParser) acceptEnd(end string) bool {
	if end != "" {
		return p.accept(end)
	}
	p.space()
	at := p.pos
	if p.peek() == '\n' {
		p.pos++
		if !p.startLine() {
			p.pos = at
		}
	}
	if p.pos == len(p.in) {
		return true
	}
	p.pos = at
	return false
}

// items reads values separated by commas up to the end: a list, or else a tuple
// or, without any comma, the one value.
func (p *literalParser) items(end string, list bool) (Value, error) {
	var items []Value
	comma := false
	for !p.acceptEnd(end) {
		if len(items) > 0 && !comma {
			return nil, p.fail("expected a comma")
		}
		x, err := p.value()
		if err != nil {
			return nil, err
		}
		items = append(items, x)
		comma = p.accept(",")
	}
	switch {
	case !list && len(items) == 1 && !comma:
		return items[0], nil
	case len(items) == 0 && end == "":
		return nil, p.fail("nothing there")
	}
	t := newTuple(items)
	if list {
		return t.List, nil
	}
	return t, nil
}

func (p *literalParser) value() (Value, error) {
	p.space()
	p.signed = false
	switch c := p.peek(); {
	case c == '(' || c == '[' || c == '{':
		return p.container(c)
	case c == '+' || c == '-':
		p.pos++
		return p.signedNumber(c == '-')
	case c >= '0' && c <= '9' || c == '.':
		return p.number()
	case c == '\'' || c == '"':
		return p.strings()
	case isNameByte(c):
		return p.word()
	default:
		return nil, p.fail("unexpected character")
	}
}

const maxLiteralDepth = 200 // as in Python's tokenizer

func (p *literalParser) container(open byte) (Value, error) {
	p.pos++
	if p.depth++; p.depth > maxLiteralDepth {
		return nil, p.fail("too many brackets")
	}
	defer func() { p.depth-- }()
	switch open {
	case '[':
		return p.items("]", true)
	case '(':
		return p.items(")", false)
	default:
		return p.dictOrSet()
	}
}

func (p *literalParser) dictOrSet() (Value, error) {
	d, s := &Dict{}, NewSet()
	comma := true
	for !p.accept("}") {
		if !comma {
			return nil, p.fail("expected a comma")
		}
		x, err := p.value()
		if err != nil {
			return nil, err
		}
		if !hashable(x) {
			return nil, p.fail("unhashable value")
		}
		if p.accept(":") {
			y, err := p.value()
			if err != nil {
				return nil, err
			}
			key := keyText(x)
			if s, ok := x.(Str); ok {
				key = string(s)
			}
			d.Set(key, plain(y))
		} else {
			s.Add(plain(x))
		}
		if d.Len() > 0 && s.Len() > 0 {
			return nil, p.fail("a dict and a set in one")
		}
		comma = p.accept(",")
	}
	if s.Len() > 0 {
		return s, nil
	}
	return d, nil
}

// signedNumber reads what follows a sign: a number without another one.
func (p *literalParser) signedNumber(negative bool) (Value, error) {
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	if p.signed {
		return nil, p.fail("two signs")
	}
	p.signed = true
	b := &BigInt{}
	switch n := v.(type) {
	case Int:
		b.SetInt64(int64(n))
	case *BigInt:
		b.Set(&n.Int)
	case Float:
		if negative {
			return -n, nil
		}
		return n, nil
	default:
		return nil, p.fail("a sign before something that is not a number")
	}
	if negative {
		b.Neg(&b.Int)
	}
	return smallest(&b.Int), nil
}

// smallest returns an int as an Int if it fits.
func smallest(n *big.Int) Value {
	if n.IsInt64() {
		return Int(n.Int64())
	}
	b := &BigInt{}
	b.Set(n)
	return b
}

func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c >= utf8.RuneSelf
}

// digitRun reads digits of a base, single underscores between them allowed.
func (p *literalParser) digitRun(base int) string {
	var b strings.Builder
	for ; p.pos < len(p.in); p.pos++ {
		c := p.in[p.pos]
		if c == '_' && b.Len() > 0 && p.pos+1 < len(p.in) && digitOf(p.in[p.pos+1]) < base {
			continue
		}
		if digitOf(c) >= base {
			break
		}
		b.WriteByte(c)
	}
	return b.String()
}

func digitOf(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	default:
		return 99
	}
}

func (p *literalParser) number() (Value, error) {
	v, err := p.unsigned()
	if err == nil && (isNameByte(p.peek()) || p.peek() == '.') { // "1j", "1abc", "1.2.3"
		err = p.fail("bad number")
	}
	return v, err
}

func (p *literalParser) unsigned() (Value, error) {
	if p.pos+1 < len(p.in) {
		base := 0
		switch strings.ToLower(p.in[p.pos : p.pos+2]) {
		case "0x":
			base = 16
		case "0o":
			base = 8
		case "0b":
			base = 2
		}
		if base > 0 {
			p.pos += 2
			if p.peek() == '_' { // allowed after the prefix
				p.pos++
			}
			n, ok := new(big.Int).SetString(p.digitRun(base), base)
			if !ok {
				return nil, p.fail("bad number")
			}
			return smallest(n), nil
		}
	}
	text, isFloat := p.digitRun(10), false
	if p.peek() == '.' {
		p.pos++
		fraction := p.digitRun(10)
		if text == "" && fraction == "" {
			return nil, p.fail("bad number")
		}
		text, isFloat = text+"."+fraction, true
	}
	if c := p.peek(); c == 'e' || c == 'E' {
		p.pos++
		sign := ""
		if c := p.peek(); c == '+' || c == '-' {
			p.pos++
			sign = string(c)
		}
		exponent := p.digitRun(10)
		if exponent == "" {
			return nil, p.fail("bad number")
		}
		text, isFloat = text+"e"+sign+exponent, true
	}
	if isFloat {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) { // 1e999 is inf
			return nil, p.fail("bad number")
		}
		return Float(f), nil
	}
	if strings.HasPrefix(text, "0") && strings.Trim(text, "0") != "" {
		return nil, p.fail("a number with a leading zero")
	}
	v, ok := parseInt(text)
	if !ok {
		return nil, p.fail("bad number")
	}
	return v, nil
}

// word reads a constant, the empty set, or a string with a prefix.
func (p *literalParser) word() (Value, error) {
	start := p.pos
	for p.pos < len(p.in) && isNameByte(p.in[p.pos]) {
		p.pos++
	}
	if c := p.peek(); c == '\'' || c == '"' {
		p.pos = start
		return p.strings()
	}
	switch p.in[start:p.pos] {
	case "None":
		return nil, nil
	case "True":
		return Bool(true), nil
	case "False":
		return Bool(false), nil
	case "set":
		if p.accept("(") {
			p.depth++
			closed := p.accept(")")
			p.depth--
			if closed {
				return NewSet(), nil
			}
		}
	}
	return nil, p.fail("a name")
}

// strings reads one or more strings, which Python joins.
func (p *literalParser) strings() (Value, error) {
	var b strings.Builder
	for {
		p.space()
		at := p.pos
		for p.pos < len(p.in) && isNameByte(p.in[p.pos]) {
			p.pos++
		}
		prefix := strings.ToLower(p.in[at:p.pos])
		if c := p.peek(); c != '\'' && c != '"' {
			p.pos = at
			return Str(b.String()), nil
		}
		if prefix != "" && prefix != "r" && prefix != "u" {
			return nil, p.fail("a string with a prefix that has no Value")
		}
		if err := p.string(&b, prefix == "r"); err != nil {
			return nil, err
		}
	}
}

func (p *literalParser) string(b *strings.Builder, raw bool) error {
	quote := p.in[p.pos : p.pos+1]
	if triple := strings.Repeat(quote, 3); strings.HasPrefix(p.in[p.pos:], triple) {
		quote = triple
	}
	p.pos += len(quote)
	for p.pos < len(p.in) {
		rest := p.in[p.pos:]
		switch {
		case strings.HasPrefix(rest, quote):
			p.pos += len(quote)
			return nil
		case rest[0] == '\n' && len(quote) == 1:
			return p.fail("a string that is not closed")
		case rest[0] == '\\' && len(rest) > 1 && raw:
			b.WriteString(rest[:2])
			p.pos += 2
		case rest[0] == '\\' && len(rest) > 1:
			if err := p.escape(b); err != nil {
				return err
			}
		default:
			b.WriteByte(rest[0])
			p.pos++
		}
	}
	return p.fail("a string that is not closed")
}

func (p *literalParser) escape(b *strings.Builder) error {
	c := p.in[p.pos+1]
	p.pos += 2
	digits := 0
	switch c {
	case '\n':
	case '\\', '\'', '"':
		b.WriteByte(c)
	case 'a', 'b', 'f', 'n', 'r', 't', 'v':
		b.WriteByte("\a\b\f\n\r\t\v"[strings.IndexByte("abfnrtv", c)])
	case '0', '1', '2', '3', '4', '5', '6', '7':
		n := rune(c - '0')
		for i := 0; i < 2 && p.peek() >= '0' && p.peek() <= '7'; i++ {
			n = n*8 + rune(p.peek()-'0')
			p.pos++
		}
		b.WriteRune(n)
	case 'x':
		digits = 2
	case 'u':
		digits = 4
	case 'U':
		digits = 8
	case 'N':
		return p.fail(`a \N{...} escape`)
	default:
		b.WriteByte('\\')
		b.WriteByte(c)
	}
	if digits == 0 {
		return nil
	}
	n := 0
	for range digits {
		n = n*16 + digitOf(p.peek())
		if digitOf(p.peek()) >= 16 || n > utf8.MaxRune {
			return p.fail("a bad escape")
		}
		p.pos++
	}
	b.WriteRune(rune(n))
	return nil
}
