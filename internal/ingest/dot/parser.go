package dot

import (
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Read converts DOT to the document that "dot -Txdot_json" makes of it.
func Read(data []byte) (*graph.Dict, error) {
	g, err := Parse(data)
	if err != nil {
		return nil, err
	}
	return g.JSON(), nil
}

// Parse reads one DOT graph.
func Parse(data []byte) (*Graph, error) {
	p := &parser{lexer: lexer{src: strings.TrimPrefix(string(data), "\ufeff"), line: 1}}
	if !utf8.Valid(data) {
		return nil, p.errorf("not valid UTF-8")
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	return p.graph()
}

type parser struct {
	lexer
	tok token
}

type attribute struct{ name, value string }

func (p *parser) advance() (err error) {
	p.tok, err = p.next()
	return err
}

func (p *parser) is(k kind, text string) bool { return p.tok.kind == k && p.tok.text == text }

func (p *parser) unexpected(wanted string) error {
	return &SyntaxError{p.tok.line, "found " + p.tok.String() + " instead of " + wanted}
}

// accept skips the token if it is the given one.
func (p *parser) accept(k kind, text string) (bool, error) {
	if !p.is(k, text) {
		return false, nil
	}
	return true, p.advance()
}

func (p *parser) expect(text string) error {
	ok, err := p.accept(punct, text)
	if err == nil && !ok {
		return p.unexpected(`"` + text + `"`)
	}
	return err
}

// atom reads a value: an identifier, or quoted strings joined by "+".
func (p *parser) atom(wanted string) (token, error) {
	t := p.tok
	if t.kind != atom {
		return t, p.unexpected(wanted)
	}
	quoted := p.src[p.pos-1] == '"' && !t.html
	if err := p.advance(); err != nil {
		return t, err
	}
	for quoted && p.is(punct, "+") {
		if err := p.advance(); err != nil {
			return t, err
		}
		if p.tok.kind != atom || p.tok.html || p.src[p.pos-1] != '"' {
			return t, p.unexpected("a quoted string")
		}
		t.text += p.tok.text
		if err := p.advance(); err != nil {
			return t, err
		}
	}
	return t, nil
}

// name reads an atom that names something.
func (p *parser) name(wanted string) (string, error) {
	t, err := p.atom(wanted)
	if err == nil && t.html {
		return "", &SyntaxError{t.line, "an HTML string as a name is not supported"}
	}
	return t.text, err
}

func (p *parser) graph() (*Graph, error) {
	strict, err := p.accept(keyword, "strict")
	if err != nil {
		return nil, err
	}
	directed := p.is(keyword, "digraph")
	if !directed && !p.is(keyword, "graph") {
		return nil, p.unexpected(`"digraph" or "graph"`)
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	name, named := "", p.tok.kind == atom
	if named {
		if name, err = p.name("a name"); err != nil {
			return nil, err
		}
	}
	g := newGraph(name, named, directed, strict)
	if err := p.body(g); err != nil {
		return nil, err
	}
	if p.tok.kind != eof {
		return nil, p.unexpected("the end of the file")
	}
	return g, nil
}

func (p *parser) body(g *Graph) error {
	if err := p.expect("{"); err != nil {
		return err
	}
	for !p.is(punct, "}") {
		if err := p.statement(g); err != nil {
			return err
		}
		if _, err := p.accept(punct, ";"); err != nil {
			return err
		}
	}
	return p.advance()
}

func (p *parser) statement(g *Graph) error {
	if p.tok.kind == keyword && p.tok.text != "subgraph" {
		kinds := map[string]int{"graph": graphAttr, "node": nodeAttr, "edge": edgeAttr}
		kind, ok := kinds[p.tok.text]
		if !ok {
			return p.unexpected("a statement")
		}
		if err := p.advance(); err != nil {
			return err
		}
		if !p.is(punct, "[") {
			return p.unexpected(`"["`)
		}
		attrs, err := p.attributes()
		if err != nil {
			return err
		}
		for _, a := range attrs {
			if kind == edgeAttr && a.name == "key" {
				continue
			}
			if kind == graphAttr && a.name == "rank" {
				return p.errorf("rank sets are not supported")
			}
			g.setDefault(kind, a.name, a.value)
		}
		return nil
	}
	if p.tok.kind == atom {
		// "name = value" sets an attribute of the graph.
		save := *p
		name, err := p.name("a name")
		if err != nil {
			return err
		}
		if p.is(punct, "=") {
			if err := p.advance(); err != nil {
				return err
			}
			value, err := p.atom("a value")
			if err != nil {
				return err
			}
			if err := p.known(name, value); err != nil {
				return err
			}
			if name == "rank" {
				return &SyntaxError{value.line, "rank sets are not supported"}
			}
			g.setDefault(graphAttr, name, value.text)
			return nil
		}
		*p = save
	}
	return p.compound(g)
}

// known refuses the attributes that change how Graphviz writes the document.
func (p *parser) known(name string, value token) error {
	if strings.HasPrefix(name, "_") && strings.HasSuffix(name, "draw_") {
		return &SyntaxError{value.line, "drawing attribute " + name + " is not supported"}
	}
	if charset := strings.ToLower(value.text); name == "charset" && charset != "utf-8" && charset != "utf8" {
		return &SyntaxError{value.line, "charset " + value.text + " is not supported"}
	}
	return nil
}

// attributes reads any number of [name=value, ...] lists.
func (p *parser) attributes() ([]attribute, error) {
	var attrs []attribute
	for {
		if ok, err := p.accept(punct, "["); err != nil || !ok {
			return attrs, err
		}
		for !p.is(punct, "]") {
			name, err := p.name("an attribute")
			if err != nil {
				return nil, err
			}
			if err := p.expect("="); err != nil {
				return nil, err
			}
			value, err := p.atom("a value")
			if err != nil {
				return nil, err
			}
			if err := p.known(name, value); err != nil {
				return nil, err
			}
			attrs = append(attrs, attribute{name, value.text})
			if ok, err := p.accept(punct, ","); err != nil {
				return nil, err
			} else if !ok {
				if _, err := p.accept(punct, ";"); err != nil {
					return nil, err
				}
			}
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
}

// operand is one end of an edge statement: nodes, or the nodes of a subgraph.
type operand struct {
	nodes []*Node
	ports []string
	sub   *Graph
}

func (o operand) all() ([]*Node, []string) {
	if o.sub != nil {
		nodes := o.sub.Nodes()
		return nodes, make([]string, len(nodes))
	}
	return o.nodes, o.ports
}

// compound is a node, edge or subgraph statement.
func (p *parser) compound(g *Graph) error {
	first, err := p.operand(g)
	if err != nil {
		return err
	}
	operands := []operand{first}
	for p.is(punct, "->") || p.is(punct, "--") {
		if directed := p.is(punct, "->"); directed != g.Directed {
			return &SyntaxError{p.tok.line, p.tok.text + " does not fit the kind of graph"}
		}
		if err := p.advance(); err != nil {
			return err
		}
		next, err := p.operand(g)
		if err != nil {
			return err
		}
		operands = append(operands, next)
	}
	attrs, err := p.attributes()
	if err != nil {
		return err
	}
	if len(operands) == 1 {
		for _, a := range attrs {
			g.declare(nodeAttr, a.name)
			for _, n := range first.nodes {
				n.Attrs[a.name] = a.value
			}
		}
		return nil
	}
	var key *string
	for i, a := range attrs {
		if a.name == "key" {
			key = &attrs[i].value
			continue
		}
		g.declare(edgeAttr, a.name)
	}
	for i := range operands[1:] {
		tails, tailPorts := operands[i].all()
		heads, headPorts := operands[i+1].all()
		for t, tail := range tails {
			for h, head := range heads {
				g.connect(tail, head, key, attrs, tailPorts[t], headPorts[h])
			}
		}
	}
	return nil
}

func (g *Graph) connect(tail, head *Node, key *string, attrs []attribute, tailPort, headPort string) {
	e := g.edge(tail, head, key)
	if e == nil {
		return
	}
	if e.Tail != tail { // an undirected edge that was written the other way
		tailPort, headPort = headPort, tailPort
	}
	for _, port := range []attribute{{"tailport", tailPort}, {"headport", headPort}} {
		if port.value != "" {
			g.declare(edgeAttr, port.name)
			e.Attrs[port.name] = port.value
		}
	}
	for _, a := range attrs {
		if a.name != "key" {
			e.Attrs[a.name] = a.value
		}
	}
}

func (p *parser) operand(g *Graph) (operand, error) {
	if p.is(keyword, "subgraph") || p.is(punct, "{") {
		sub, err := p.subgraph(g)
		return operand{sub: sub}, err
	}
	var o operand
	for {
		name, err := p.name("a node")
		if err != nil {
			return o, err
		}
		port := ""
		for i := 0; i < 2 && p.is(punct, ":"); i++ {
			if err := p.advance(); err != nil {
				return o, err
			}
			part, err := p.name("a port")
			if err != nil {
				return o, err
			}
			if port != "" {
				port += ":"
			}
			port += part
		}
		o.nodes = append(o.nodes, g.node(name))
		o.ports = append(o.ports, port)
		if ok, err := p.accept(punct, ","); err != nil || !ok {
			return o, err
		}
	}
}

func (p *parser) subgraph(g *Graph) (*Graph, error) {
	name, named := "", false
	if ok, err := p.accept(keyword, "subgraph"); err != nil {
		return nil, err
	} else if ok && p.tok.kind == atom {
		named = true
		if name, err = p.name("a name"); err != nil {
			return nil, err
		}
	}
	if !p.is(punct, "{") {
		return nil, p.unexpected(`"{"`)
	}
	sub := g.subgraph(name, named)
	return sub, p.body(sub)
}
