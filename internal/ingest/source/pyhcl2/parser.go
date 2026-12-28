package pyhcl2

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SyntaxError says where a text stops being HCL for python-hcl2. It may still
// be HCL for Terraform.
type SyntaxError struct {
	Line, Column int // from 1; the column counts characters
	Message      string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// rule is a rule of the grammar: what to do with its last size symbols.
type rule struct {
	origin symbol
	size   uint8
	name   string // of the node
	splice bool   // the node's children go into its parent
	single bool   // a node with one child is replaced by the child
}

// node is a node of the syntax tree, or a token if name is "".
type node struct {
	name     string
	token    token
	children []*node
}

type parser struct {
	text  string
	stack []uint16 // states
	nodes []*node
}

// parse returns the syntax tree of a text.
func parse(text string) (*node, error) {
	// python-hcl2 does the same, since its grammar has no end of file.
	p := &parser{text: text + "\n", stack: []uint16{startState}}

	// The post-lexer: a newline is held back until the next token is known, and
	// joined to it if that is an operator, so that an expression can go on in
	// the next line. As in the original, the next token is therefore read in the
	// state from before the newline.
	var held *token
	for pos := 0; ; {
		t, ok := scanners[states[p.state()].scanner].next(p.text, pos)
		if !ok {
			return nil, p.errorAt(t)
		}
		pos = t.pos + len(t.text)
		if held != nil {
			if continuesLine(t.kind) {
				t.text = held.text + t.text
			} else if err := p.feed(*held); err != nil {
				return nil, err
			}
			held = nil
		}
		if t.kind == tNlOrComment {
			held = &t
			continue
		}
		if err := p.feed(t); err != nil {
			return nil, err
		}
		if t.kind == tEnd {
			return p.nodes[len(p.nodes)-1], nil
		}
	}
}

// continuesLine reports whether a line can start with the operator. Minus
// cannot, for it may also be a sign.
func continuesLine(kind symbol) bool {
	switch kind { //nolint:exhaustive // these are the ones
	case tDoubleEq, tNeq, tLt, tGt, tLeq, tGeq, tAsterisk, tSlash, tPercent, tDoubleAmp, tDoublePipe, tPlus, tQmark:
		return true
	default:
		return false
	}
}

func (p *parser) state() uint16 { return p.stack[len(p.stack)-1] }

// action returns what to do in the present state on a symbol.
func (p *parser) action(s symbol) (int16, bool) {
	row := rows[states[p.state()].row]
	for i := 0; i < len(row); i += 2 {
		if row[i] == int16(s) {
			return row[i+1], true
		}
	}
	return 0, false
}

// feed gives a token to the parser, which reduces as many rules as it can and
// then shifts it.
func (p *parser) feed(t token) error {
	for {
		action, ok := p.action(t.kind)
		if !ok {
			return p.errorAt(t)
		}
		if action >= 0 {
			p.push(action, &node{token: t})
			return nil
		}
		r := rules[-1-action]
		p.reduce(r)
		if t.kind == tEnd && p.state() == endState {
			return nil
		}
	}
}

func (p *parser) push(state int16, n *node) {
	p.stack = append(p.stack, uint16(state)) //nolint:gosec // states are not negative
	p.nodes = append(p.nodes, n)
}

func (p *parser) reduce(r rule) {
	from := len(p.nodes) - int(r.size)
	n := &node{name: r.name}
	for i, child := range p.nodes[from:] {
		switch {
		case child.name == "" || !strings.HasPrefix(child.name, "_"):
			n.children = append(n.children, child)
		case i == 0:
			// Take over the list of a left recursion, or long ones cost
			// quadratic time.
			n.children = child.children
		default:
			n.children = append(n.children, child.children...)
		}
	}
	p.stack = p.stack[:len(p.stack)-int(r.size)]
	p.nodes = p.nodes[:from]
	if r.single && len(n.children) == 1 {
		n = n.children[0]
	}
	state, _ := p.action(r.origin) // always there in an LALR table
	p.push(state, n)
}

func (p *parser) errorAt(t token) error {
	before := p.text[:t.pos]
	line := strings.LastIndexByte(before, '\n') + 1
	message := "unexpected end of file"
	if rest := p.text[t.pos:]; strings.TrimSpace(rest) != "" {
		if t.text == "" {
			r, _ := utf8.DecodeRuneInString(rest)
			t.text = string(r)
		}
		message = fmt.Sprintf("unexpected %.40q", t.text)
	}
	return &SyntaxError{
		Line:    1 + strings.Count(before, "\n"),
		Column:  1 + utf8.RuneCountInString(before[line:]),
		Message: message,
	}
}
