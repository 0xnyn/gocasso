package pyhcl2

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Parse reads HCL, a .tf or .tfvars file, and returns what python-hcl2's
// loads returns with TerraVision's options. Any error means that the reference
// cannot read the text either; it is a [*SyntaxError] if the grammar is why.
//
// The text is taken as it is. Python turns CRLF into LF when it reads a file;
// the caller must do that.
func Parse(text string) (*graph.Dict, error) {
	start, err := parse(text)
	if err != nil {
		return nil, err
	}
	s := serializer{}
	d := s.body(start.children[0])
	if s.err != nil {
		return nil, s.err
	}
	return d, nil
}

// serializer turns the syntax tree into values. The methods return anything
// after an error; the first one is kept.
//
// "inside" is SerializationContext.inside_dollar_string: the value becomes part
// of an expression's text, where strings keep their quotes and escapes, and
// lists and objects are text as well.
type serializer struct{ err error }

func (s *serializer) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

// parts returns the children that are nodes, without newlines and comments.
func (n *node) parts() []*node {
	var parts []*node
	for _, child := range n.children {
		if child.name != "" && child.name != "new_line_or_comment" {
			parts = append(parts, child)
		}
	}
	return parts
}

// has reports whether a token of the kind is among the children.
func (n *node) has(kind symbol) bool { return n.count(kind) > 0 }

func (n *node) count(kind symbol) int {
	count := 0
	for _, child := range n.children {
		if child.name == "" && child.token.kind == kind {
			count++
		}
	}
	return count
}

// word is the text of a node with a single token.
func (n *node) word() string { return n.children[0].token.text }

func (s *serializer) body(n *node) *graph.Dict {
	result := &graph.Dict{}
	attributes := map[string]bool{}
	for _, child := range n.parts() {
		parts := child.parts()
		name := parts[0].word()
		if child.name == "attribute" {
			// An attribute replaces blocks of its name, the other way round is an
			// error.
			attributes[name] = true
			result.Set(name, s.value(parts[1], false))
			continue
		}
		if attributes[name] {
			s.fail(fmt.Errorf("attribute %s is already defined", name))
			return result
		}
		blocks := result.GetList(name)
		if blocks == nil {
			blocks = graph.NewList()
			result.Set(name, blocks)
		}
		blocks.Append(s.block(child, parts[len(parts)-1]))
	}
	return result
}

// block returns the body in a dict for each label.
//
// Upstream quirk (KW-187): a newline or a comment between the labels and the brace counts
// as another label, with its text as the name.
func (s *serializer) block(n, body *node) *graph.Dict {
	result := s.body(body)
	// After the type and before the brace.
	labels := n.children[1:slices.IndexFunc(n.children, func(c *node) bool { return c.token.kind == tLbrace })]
	for _, l := range slices.Backward(labels) {
		label := ""
		switch l.name {
		case "string":
			label = s.str(l, false)
		case "new_line_or_comment":
			for _, line := range l.children {
				label += line.token.text
			}
		default:
			label = l.word()
		}
		labelled := &graph.Dict{}
		labelled.Set(label, result)
		result = labelled
	}
	return result
}

// text is str() of the value inside an expression.
func (s *serializer) text(n *node) string { return graph.PyStr(s.value(n, true)) }

// value returns the value of an expression.
func (s *serializer) value(n *node, inside bool) graph.Value {
	switch n.name {
	case "expr_term":
		value := s.value(n.parts()[0], inside)
		if !n.has(tLpar) {
			return value
		}
		text := "(" + unwrap(graph.PyStr(value)) + ")"
		if isWrapped(value) || !inside {
			return graph.Str(wrap(text))
		}
		return graph.Str(text)
	case "string":
		return graph.Str(s.str(n, inside))
	case "int_lit":
		return s.integer(n.word())
	case "float_lit":
		return s.float(n.word(), inside)
	case "literal_value":
		if inside {
			return graph.Str(n.word())
		}
		switch n.word() {
		case "true":
			return graph.Bool(true)
		case "false":
			return graph.Bool(false)
		default:
			return nil
		}
	case "identifier", "keyword":
		// Upstream quirk (KW-187): a bare name is text without ${}, so that a = b and
		// a = "b" are the same.
		return graph.Str(n.word())
	case "heredoc_template":
		return graph.Str(heredoc(n.word(), "<<"))
	case "heredoc_template_trim":
		return graph.Str(trimmedHeredoc(n.word()))
	case "template_string":
		text := strings.TrimPrefix(n.word(), `\"`)
		return graph.Str(strings.TrimSuffix(text, `\"`))
	case "tuple":
		if !inside {
			list := graph.NewList()
			for _, element := range n.parts() {
				list.Append(s.value(element, false))
			}
			return list
		}
		return graph.Str("[" + s.join(n) + "]")
	case "object":
		return s.object(n, inside)
	case "unary_op":
		return s.unary(n, inside)
	default:
		text := s.operation(n)
		if !inside {
			text = wrap(text)
		}
		return graph.Str(text)
	}
}

// join returns the texts of the parts with commas in between.
func (s *serializer) join(n *node) string {
	var texts []string
	for _, part := range n.parts() {
		texts = append(texts, s.text(part))
	}
	return strings.Join(texts, ", ")
}

// operation returns the text of what is always an expression.
func (s *serializer) operation(n *node) string {
	parts := n.parts()
	switch n.name {
	case "conditional":
		return s.text(parts[0]) + " ? " + s.text(parts[1]) + " : " + s.text(parts[2])
	case "binary_op":
		term := parts[1].parts()
		return s.text(parts[0]) + " " + operator(term[0]) + " " + s.text(term[1])
	case "function_call":
		var names []string
		arguments := ""
		for _, part := range parts {
			if part.name == "identifier" {
				names = append(names, part.word())
				continue
			}
			arguments = s.join(part)
			if part.has(tEllipsis) {
				arguments += " ..."
			}
		}
		return strings.Join(names, "::") + "(" + arguments + ")"
	case "index_expr_term", "get_attr_expr_term", "attr_splat_expr_term", "full_splat_expr_term":
		return s.text(parts[0]) + s.accessor(parts[1])
	case "for_tuple_expr":
		return "[" + s.forIntro(parts[0]) + s.forResult(parts[1]) + s.forCondition(parts[2:]) + "]"
	case "for_object_expr":
		ellipsis := ""
		if n.has(tEllipsis) {
			ellipsis = "..."
		}
		return "{" + s.forIntro(parts[0]) + s.text(parts[1]) + " => " + s.forResult(parts[2]) + ellipsis +
			s.forCondition(parts[3:]) + "}"
	default:
		s.fail(errors.New("pyhcl2: no text for a " + n.name))
		return ""
	}
}

// operator returns a binary operator's text without the newline before it.
//
// Upstream quirk (KW-187): a comment line before the operator is not taken off, and
// becomes part of the expression.
func operator(n *node) string { return graph.PyStrip(n.word()) }

// accessor returns the text of an index, an attribute or a splat with what
// follows it.
func (s *serializer) accessor(n *node) string {
	parts := n.parts()
	switch n.name {
	case "get_attr":
		return "." + parts[0].word()
	case "short_index":
		return "." + graph.PyStr(s.integer(n.children[1].token.text))
	case "braces_index":
		return "[" + s.text(parts[0]) + "]"
	}
	text := "[*]"
	if n.name == "attr_splat" {
		text = ".*"
	}
	for _, part := range parts {
		text += s.accessor(part)
	}
	return text
}

func (s *serializer) forIntro(n *node) string {
	parts := n.parts()
	text := "for " + parts[0].word()
	if n.has(tComma) {
		text += ", " + parts[1].word()
	}
	return text + " in " + s.text(parts[len(parts)-1]) + " : "
}

// forResult returns the text of what a for expression makes of each item.
//
// Upstream quirk (KW-187): a number there, as in [for x in y : 1], is a TypeError, so
// that the whole file is lost.
func (s *serializer) forResult(n *node) string {
	text, ok := s.value(n, true).(graph.Str)
	if !ok {
		s.fail(errors.New("python-hcl2 cannot read a for expression that results in a number"))
	}
	return string(text)
}

func (s *serializer) forCondition(parts []*node) string {
	if len(parts) == 0 {
		return ""
	}
	return " if " + s.text(parts[0].parts()[0])
}

func (s *serializer) object(n *node, inside bool) graph.Value {
	dict := &graph.Dict{}
	var texts []string
	for _, element := range n.parts() {
		parts := element.parts()
		key := s.key(parts[0].parts()[0], inside)
		if inside {
			texts = append(texts, key+" = "+s.text(parts[1]))
		} else {
			dict.Set(key, s.value(parts[1], false))
		}
	}
	if inside {
		return graph.Str("{" + strings.Join(texts, ", ") + "}")
	}
	return dict
}

func (s *serializer) key(n *node, inside bool) string {
	if n.name == "expr_term" && !n.has(tLpar) {
		switch literal := n.parts()[0]; literal.name {
		case "literal_value":
			return literal.word()
		case "identifier", "string", "int_lit", "float_lit":
			return graph.PyStr(s.value(literal, inside))
		}
	}
	if n.name == "keyword" {
		return n.word()
	}
	text := s.text(n)
	if !inside {
		text = wrap(text)
	}
	return text
}

func (s *serializer) unary(n *node, inside bool) graph.Value {
	sign := n.children[0].token.text
	operand := s.value(n.parts()[0], true)
	if !inside && sign == "-" {
		switch v := operand.(type) {
		case graph.Int:
			return -v // never the smallest int64: the operand has no sign of its own
		case *graph.BigInt:
			return integer(new(big.Int).Neg(&v.Int))
		case graph.Float:
			return -v
		}
	}
	text := sign + graph.PyStr(operand)
	if !inside {
		text = wrap(text)
	}
	return graph.Str(text)
}

// maxIntDigits is where Python refuses to convert a text to an int.
const maxIntDigits = 4300

func (s *serializer) integer(text string) graph.Value {
	i, ok := new(big.Int).SetString(text, 10)
	if !ok || len(strings.TrimPrefix(text, "-")) > maxIntDigits {
		s.fail(fmt.Errorf("bad integer %.20s", text))
		return nil
	}
	return integer(i)
}

func integer(i *big.Int) graph.Value {
	if i.IsInt64() {
		return graph.Int(i.Int64())
	}
	b := &graph.BigInt{}
	b.Set(i)
	return b
}

// float returns a number, or the text if it has an exponent.
func (s *serializer) float(text string, inside bool) graph.Value {
	if strings.ContainsAny(text, "eE") {
		if !inside {
			text = wrap(text)
		}
		return graph.Str(text)
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(f, 0) {
		s.fail(fmt.Errorf("bad number %.20s", text))
	}
	return graph.Float(f)
}

// isWrapped is is_dollar_string. It looks at the ends only, so "${a}-${b}"
// counts as well.
func isWrapped(v graph.Value) bool {
	text, ok := v.(graph.Str)
	return ok && strings.HasPrefix(string(text), "${") && strings.HasSuffix(string(text), "}")
}

// wrap is to_dollar_string.
func wrap(text string) string {
	if isWrapped(graph.Str(text)) {
		return text
	}
	return "${" + text + "}"
}

// unwrap is unwrap_dollar_string.
func unwrap(text string) string {
	if isWrapped(graph.Str(text)) {
		return text[2 : len(text)-1]
	}
	return text
}

// str returns the text of a quoted string: its value, or inside an expression
// its source with the quotes.
func (s *serializer) str(n *node, inside bool) string {
	parts := n.parts()
	nested, err := findDirectives(parts)
	if err != nil {
		s.fail(err)
		return ""
	}
	var b strings.Builder
	for i, part := range parts {
		content := part.children[0]
		text := s.stringPart(content)
		// Upstream quirk (KW-187): between %{ if } and %{ endif } escapes stay.
		if !inside && !nested[i] && content.token.kind == tStringChars {
			text = unescape(text)
		}
		b.WriteString(text)
	}
	if inside {
		return `"` + b.String() + `"`
	}
	return b.String()
}

func (s *serializer) stringPart(n *node) string {
	if n.name == "" {
		return n.token.text
	}
	if n.name == "interpolation" {
		return wrap(s.text(n.parts()[0]))
	}
	word, parts := "", n.parts()
	switch n.name {
	case "template_if_start":
		word = "if " + s.text(parts[0])
	case "template_for_start":
		word = "for " + parts[0].word()
		if n.has(tComma) {
			word += ", " + parts[1].word()
		}
		word += " in " + s.text(parts[len(parts)-1])
	default:
		word = strings.TrimPrefix(n.name, "template_")
	}
	open, end := "%{ ", " }"
	if n.children[1].token.kind == tStripMarker {
		open = "%{~ "
	}
	if n.children[len(n.children)-2].token.kind == tStripMarker {
		end = " ~}"
	}
	return open + word + end
}

// findDirectives tells which parts are between the start and the end of an
// %{ if } or a %{ for }. It returns an error if one has no end.
//
// Upstream quirk (KW-187): ends without a start are let through.
func findDirectives(parts []*node) (nested []bool, err error) {
	var open []string
	for _, part := range parts {
		name := part.children[0].name
		top := ""
		if len(open) > 0 {
			top = open[len(open)-1]
		}
		nested = append(nested, top != "")
		switch {
		case name == "template_if_start" || name == "template_for_start":
			open = append(open, name)
		case name == "template_else" && top == "template_if_start":
			open[len(open)-1] = name
		case name == "template_endif" && (top == "template_if_start" || top == "template_else"),
			name == "template_endfor" && top == "template_for_start":
			open = open[:len(open)-1]
		}
	}
	if len(open) == 0 {
		return nested, nil
	}
	if open[len(open)-1] == "template_for_start" {
		return nil, errors.New("unterminated template for directive")
	}
	return nil, errors.New("unterminated template if directive")
}

// unescape is process_escape_sequences: escapes it does not know stay.
func unescape(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '\\' || i+1 == len(text) {
			b.WriteByte(text[i])
			continue
		}
		i++
		switch text[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '"', '\\':
			b.WriteByte(text[i])
		default:
			if r, n := unicodeEscape(text[i:]); n > 0 {
				b.WriteRune(r)
				i += n - 1
				continue
			}
			b.WriteByte('\\')
			b.WriteByte(text[i])
		}
	}
	return b.String()
}

// unicodeEscape reads uNNNN or UNNNNNNNN and returns its length, 0 if it is not
// a character.
func unicodeEscape(text string) (rune, int) {
	n := 0
	switch text[0] {
	case 'u':
		n = 5
	case 'U':
		n = 9
	}
	if n == 0 || len(text) < n {
		return 0, 0
	}
	code, err := strconv.ParseUint(text[1:n], 16, 32)
	if err != nil || code > utf8.MaxRune || !utf8.ValidRune(rune(code)) {
		return 0, 0
	}
	return rune(code), n
}

// heredoc returns the lines of a heredoc, without the newline of the last one.
func heredoc(text, open string) string {
	marker, start := heredocMarker(text, open)
	body := text[start:]
	body = body[:strings.LastIndex(body, marker)]
	body = strings.TrimRight(body, " \t")
	if cut, ok := strings.CutSuffix(body, "\n"); ok {
		return strings.TrimSuffix(cut, "\r")
	}
	return body
}

// trimmedHeredoc does the same for <<-, and takes the common indentation off.
// Only spaces count as indentation.
//
// Upstream quirk (KW-187): quotes and backslashes get a backslash here, but not in a
// plain heredoc.
func trimmedHeredoc(text string) string {
	lines := strings.Split(heredoc(text, "<<-"), "\n")
	indent := -1
	for _, line := range lines {
		if graph.PyStrip(line) == "" {
			continue
		}
		if n := span(line, " "); indent < 0 || n < indent {
			indent = n
		}
	}
	for i, line := range lines {
		line = line[min(max(indent, 0), len(line)):]
		lines[i] = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(line)
	}
	return strings.Join(lines, "\n")
}
