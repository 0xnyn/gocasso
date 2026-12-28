package annot

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// maxYAMLDepth is how deep collections may nest. Python gives up with a
// RecursionError at a similar depth.
const maxYAMLDepth = 200

// maxAliasNodes is how many nodes aliases may add to those that are written. In
// memory an alias is its anchor's value, as in PyYAML, but what comes after
// the decoder copies, renames and prints values as trees, and a few lines of
// aliases to aliases stand for a tree of billions ("billion laughs").
const maxAliasNodes = 50_000

// YAMLError says why a text could not be read as YAML.
type YAMLError struct {
	// Unsupported is set if the text may be good YAML that PyYAML reads, but
	// holds something that [DecodeYAML] or [graph.Value] has no place for.
	Unsupported bool

	context, problem         string
	contextMark, problemMark *mark
	position                 *int // of a character that no YAML may have
}

func (e *YAMLError) Error() string { return "YAML: " + e.Text("<input>") }

// Text is PyYAML's text for the error in a file of this name.
func (e *YAMLError) Text(name string) string {
	where := func(m *mark) string {
		return fmt.Sprintf("  in \"%s\", line %d, column %d", name, m.line+1, m.column+1)
	}
	var lines []string
	if e.context != "" {
		lines = append(lines, e.context)
	}
	if e.contextMark != nil && (e.problemMark == nil || *e.contextMark != *e.problemMark) {
		lines = append(lines, where(e.contextMark))
	}
	lines = append(lines, e.problem)
	if e.problemMark != nil {
		lines = append(lines, where(e.problemMark))
	}
	if e.position != nil {
		lines = append(lines, fmt.Sprintf("  in \"%s\", position %d", name, *e.position))
	}
	return strings.Join(lines, "\n")
}

func failYAML(context string, contextMark, problemMark *mark, format string, args ...any) {
	panic(thrown{&YAMLError{
		context: context, contextMark: contextMark,
		problem: fmt.Sprintf(format, args...), problemMark: problemMark,
	}})
}

func unsupportedYAML(at mark, format string, args ...any) {
	panic(thrown{&YAMLError{
		Unsupported: true, problem: "unsupported: " + fmt.Sprintf(format, args...), problemMark: &at,
	}})
}

// DecodeYAML reads one YAML document as PyYAML's safe_load does: YAML 1.1, so
// yes, no, on and off are booleans, 010 is eight and 1:30 is ninety. The scanner,
// the grammar and the resolution of plain scalars are ports of PyYAML's, with
// its error messages. An empty document is None.
//
// It returns a [*YAMLError] with Unsupported set, rather than another value than
// Python's, for:
//
//   - mapping keys that are not strings (1:, yes:, null:), as [graph.Dict] has
//     none;
//   - dates and times, !!binary, !!set, !!omap and !!pairs;
//   - an alias inside the value it stands for;
//   - !!int and !!float on a text that is not written as one;
//   - "\ud800" escapes, and collections nested deeper than 200, counting those
//     that an alias stands for;
//   - aliases that stand for more than 50,000 nodes in all.
//
// The last two are found while the text is read, before any value is built, so
// what it returns can be walked and copied as a tree. Everything that reads YAML
// goes through here.
func DecodeYAML(data []byte) (graph.Value, error) {
	v, err := decodeYAML(data)
	if err != nil {
		return nil, err // not what was built so far
	}
	return v, nil
}

func decodeYAML(data []byte) (v graph.Value, err error) {
	defer catch(&err)
	if data = graph.UTF8(data); !utf8.Valid(data) { // PyYAML knows UTF-16 by its mark, too
		return nil, &YAMLError{problem: "the text is not valid UTF-8"}
	}
	c := composer{scanner: newScanner(string(data)), anchors: map[string]*yamlNode{}}
	root := c.document()
	if root == nil {
		return nil, nil
	}
	b := builder{built: map[*yamlNode]graph.Value{}}
	v = b.build(root)
	// Children come after their parents, level by level, as in PyYAML: it
	// decides which of several errors is reported.
	for len(b.queue) > 0 {
		fill := b.queue[0]
		b.queue = b.queue[1:]
		fill()
	}
	return v, nil
}

type nodeKind string

const (
	scalarNode   nodeKind = "scalar"
	sequenceNode nodeKind = "sequence"
	mappingNode  nodeKind = "mapping"
)

const (
	yamlTag  = "tag:yaml.org,2002:"
	tagNull  = yamlTag + "null"
	tagBool  = yamlTag + "bool"
	tagInt   = yamlTag + "int"
	tagFloat = yamlTag + "float"
	tagStr   = yamlTag + "str"
	tagSeq   = yamlTag + "seq"
	tagMap   = yamlTag + "map"
	tagTime  = yamlTag + "timestamp"
	tagMerge = yamlTag + "merge"
	tagValue = yamlTag + "value"
)

type yamlNode struct {
	kind  nodeKind
	tag   string
	start mark
	text  string      // of a scalar
	items []*yamlNode // of a sequence
	pairs [][2]*yamlNode
	open  bool // still being read
	// size counts the node and all below it, and depth the levels, with every
	// alias written out; 0 before they are known, and for a value that is not
	// written.
	size, depth int
}

// add accounts for a child. The sums cannot overflow: [composer.measure] stops
// at a small one, and a node has no more children than the text has bytes.
func (n *yamlNode) add(child *yamlNode) {
	n.size += max(1, child.size)
	n.depth = max(n.depth, 1+max(1, child.depth))
}

// composer is PyYAML's parser and composer in one: it builds the node tree by
// recursive descent.
type composer struct {
	*scanner
	anchors map[string]*yamlNode
	handles map[string]string
	depth   int
	written int // nodes so far, without aliases
}

// measure sets the size and depth of a node that has been read, and stops at a
// document that aliases make too large. Every collection is measured as soon as
// it ends, so one that is too large is never put into another.
func (c *composer) measure(n *yamlNode) {
	n.size, n.depth = 1, 1
	for _, item := range n.items {
		n.add(item)
	}
	for _, p := range n.pairs {
		n.add(p[0])
		n.add(p[1])
	}
	c.written++
	if n.size > c.written+maxAliasNodes {
		unsupportedYAML(n.start, "aliases that stand for more than %d values", maxAliasNodes)
	}
	if n.depth > maxYAMLDepth {
		unsupportedYAML(n.start, "collections nested deeper than %d through aliases", maxYAMLDepth)
	}
}

// document reads the only document, or returns nil if there is none.
func (c *composer) document() *yamlNode {
	var root *yamlNode
	if !c.nextIs(tokDirective, tokDocStart, tokStreamEnd) {
		c.handles = defaultHandles()
		root = c.node(true, false)
	} else if _, ok := c.documentStart(); ok {
		if c.nextIs(tokDirective, tokDocStart, tokDocEnd, tokStreamEnd) {
			root = c.empty(c.next().start)
		} else {
			root = c.node(true, false)
		}
	} else {
		return nil
	}
	if c.nextIs(tokDocEnd) {
		c.get()
	}
	if at, ok := c.documentStart(); ok {
		failYAML("expected a single document in the stream", &root.start, &at, "but found another document")
	}
	return root
}

func defaultHandles() map[string]string { return map[string]string{"!": "!", "!!": yamlTag} }

// documentStart reads up to and including "---". It returns false at the end of
// the stream.
func (c *composer) documentStart() (at mark, ok bool) {
	for c.nextIs(tokDocEnd) {
		c.get()
	}
	if c.nextIs(tokStreamEnd) {
		return at, false
	}
	at = c.next().start
	c.handles = map[string]string{}
	version := false
	for c.nextIs(tokDirective) {
		t := c.get()
		switch t.value {
		case "YAML":
			if version {
				failYAML("", nil, &t.start, "found duplicate YAML directive")
			}
			if strings.TrimLeft(t.args[0], "0") != "1" {
				failYAML("", nil, &t.start, "found incompatible YAML document (version 1.* is required)")
			}
			version = true
		case "TAG":
			if _, ok := c.handles[t.args[0]]; ok {
				failYAML("", nil, &t.start, "duplicate tag handle %s", quoted(t.args[0]))
			}
			c.handles[t.args[0]] = t.args[1]
		}
	}
	for handle, prefix := range defaultHandles() {
		if _, ok := c.handles[handle]; !ok {
			c.handles[handle] = prefix
		}
	}
	if t := c.next(); t.kind != tokDocStart {
		failYAML("", nil, &t.start, "expected '<document start>', but found %s", quoted(string(t.kind)))
	}
	c.get()
	return at, true
}

// empty is the node of a value that is not written.
func (c *composer) empty(at mark) *yamlNode {
	c.written++
	return &yamlNode{kind: scalarNode, tag: tagNull, start: at}
}

// node reads a node. Outside of flow collections block is set; indentless
// allows a sequence that is no deeper than the key it belongs to.
func (c *composer) node(block, indentless bool) *yamlNode {
	if c.nextIs(tokAlias) {
		t := c.get()
		n, ok := c.anchors[t.value]
		if !ok {
			failYAML("", nil, &t.start, "found undefined alias %s", quoted(t.value))
		}
		if n.open {
			unsupportedYAML(t.start, "the alias %s inside of its own value", quoted(t.value))
		}
		return n
	}
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxYAMLDepth {
		unsupportedYAML(c.next().start, "collections nested deeper than %d", maxYAMLDepth)
	}

	var anchor, tag *token
	for (anchor == nil && c.nextIs(tokAnchor)) || (tag == nil && c.nextIs(tokTag)) {
		t := c.get()
		if t.kind == tokAnchor {
			anchor = &t
		} else {
			tag = &t
		}
	}
	start := c.next().start
	if tag != nil {
		start = tag.start
	}
	if anchor != nil && (tag == nil || anchor.start.before(start)) {
		start = anchor.start
	}
	n := &yamlNode{start: start, open: true}
	if tag != nil {
		n.tag = tag.value
		if tag.hasHandle {
			prefix, ok := c.handles[tag.handle]
			if !ok {
				failYAML("while parsing a node", &start, &tag.start, "found undefined tag handle %s", quoted(tag.handle))
			}
			n.tag = prefix + tag.value
		}
	}
	implicit := n.tag == "" || n.tag == "!"

	var read func(*yamlNode)
	switch t := c.next(); {
	case indentless && t.kind == tokBlockEntry:
		n.kind, read = sequenceNode, c.indentlessSequence
	case t.kind == tokScalar:
		c.get()
		n.kind, n.text = scalarNode, t.value
		if n.tag == "!" && strings.HasSuffix(t.value, "\n") {
			unsupportedYAML(t.start, `the tag "!" on a text that ends in a line break`)
		}
		if t.plain && n.tag == "" || n.tag == "!" {
			n.tag = resolveScalar(t.value)
		} else if n.tag == "" {
			n.tag = tagStr
		}
	case t.kind == tokFlowSeq:
		n.kind, read = sequenceNode, c.flowSequence
	case t.kind == tokFlowMap:
		n.kind, read = mappingNode, c.flowMapping
	case block && t.kind == tokBlockSeq:
		n.kind, read = sequenceNode, c.blockSequence
	case block && t.kind == tokBlockMap:
		n.kind, read = mappingNode, c.blockMapping
	case anchor != nil || tag != nil:
		n.kind = scalarNode
		if implicit {
			n.tag = tagNull
		}
	default:
		kind := "flow"
		if block {
			kind = "block"
		}
		failYAML("while parsing a "+kind+" node", &start, &t.start,
			"expected the node content, but found %s", quoted(string(t.kind)))
	}
	if anchor != nil {
		if first, ok := c.anchors[anchor.value]; ok {
			failYAML(fmt.Sprintf("found duplicate anchor %s; first occurrence", quoted(anchor.value)),
				&first.start, &start, "second occurrence")
		}
		c.anchors[anchor.value] = n
	}
	if read != nil {
		if implicit {
			n.tag = tagSeq
			if n.kind == mappingNode {
				n.tag = tagMap
			}
		}
		read(n)
	}
	n.open = false
	c.measure(n)
	return n
}

func (m mark) before(o mark) bool {
	return m.line < o.line || m.line == o.line && m.column < o.column
}

// valueUnless reads a node, or an empty one if the next token shows that there
// is none.
func (c *composer) valueUnless(at mark, block, indentless bool, stop ...tokenKind) *yamlNode {
	if c.nextIs(stop...) {
		return c.empty(at)
	}
	return c.node(block, indentless)
}

func (c *composer) blockEnd(context string, start mark) {
	if t := c.next(); t.kind != tokBlockEnd {
		failYAML(context, &start, &t.start, "expected <block end>, but found %s", quoted(string(t.kind)))
	}
	c.get()
}

func (c *composer) blockSequence(n *yamlNode) {
	start := c.get().start
	for c.nextIs(tokBlockEntry) {
		at := c.get().end
		n.items = append(n.items, c.valueUnless(at, true, false, tokBlockEntry, tokBlockEnd))
	}
	c.blockEnd("while parsing a block collection", start)
}

func (c *composer) indentlessSequence(n *yamlNode) {
	for c.nextIs(tokBlockEntry) {
		at := c.get().end
		n.items = append(n.items, c.valueUnless(at, true, false, tokBlockEntry, tokKey, tokValue, tokBlockEnd))
	}
}

func (c *composer) blockMapping(n *yamlNode) {
	start := c.get().start
	for c.nextIs(tokKey) {
		at := c.get().end
		key := c.valueUnless(at, true, true, tokKey, tokValue, tokBlockEnd)
		n.pairs = append(n.pairs, [2]*yamlNode{key, c.mappingValue(true, tokKey, tokValue, tokBlockEnd)})
	}
	c.blockEnd("while parsing a block mapping", start)
}

// mappingValue reads ":" and a value, or neither.
func (c *composer) mappingValue(block bool, stop ...tokenKind) *yamlNode {
	if !c.nextIs(tokValue) {
		return c.empty(c.next().start)
	}
	at := c.get().end
	return c.valueUnless(at, block, block, stop...)
}

// flowItems reads the items of a flow collection up to its end, commas between
// them. A comma may follow the last.
func (c *composer) flowItems(kind string, end tokenKind, item func()) {
	start := c.get().start
	for first := true; !c.nextIs(end); first = false {
		if !first {
			if t := c.next(); t.kind != tokFlowEntry {
				failYAML("while parsing a flow "+kind, &start, &t.start,
					"expected ',' or '%s', but got %s", end, quoted(string(t.kind)))
			}
			c.get()
			if c.nextIs(end) {
				break
			}
		}
		item()
	}
	c.get()
}

func (c *composer) flowSequence(n *yamlNode) {
	c.flowItems("sequence", tokFlowSeqEnd, func() {
		if !c.nextIs(tokKey) {
			n.items = append(n.items, c.node(false, false))
			return
		}
		// [a: b] holds a mapping of one pair.
		t := c.get()
		key := c.valueUnless(t.end, false, false, tokValue, tokFlowEntry, tokFlowSeqEnd)
		value := c.mappingValue(false, tokFlowEntry, tokFlowSeqEnd)
		pair := &yamlNode{kind: mappingNode, tag: tagMap, start: t.start, pairs: [][2]*yamlNode{{key, value}}}
		c.measure(pair)
		n.items = append(n.items, pair)
	})
}

func (c *composer) flowMapping(n *yamlNode) {
	c.flowItems("mapping", tokFlowMapEnd, func() {
		if !c.nextIs(tokKey) {
			key := c.node(false, false)
			n.pairs = append(n.pairs, [2]*yamlNode{key, c.empty(c.next().start)})
			return
		}
		at := c.get().end
		key := c.valueUnless(at, false, false, tokValue, tokFlowEntry, tokFlowMapEnd)
		n.pairs = append(n.pairs, [2]*yamlNode{key, c.mappingValue(false, tokFlowEntry, tokFlowMapEnd)})
	})
}

// The patterns of PyYAML's resolver.py.
var (
	yamlBool  = regexp.MustCompile(`^(?:yes|Yes|YES|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF)$`)
	yamlFloat = regexp.MustCompile(`^(?:[-+]?(?:[0-9][0-9_]*)\.[0-9_]*(?:[eE][-+][0-9]+)?` +
		`|\.[0-9][0-9_]*(?:[eE][-+][0-9]+)?` +
		`|[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+\.[0-9_]*` +
		`|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN))$`)
	yamlInt = regexp.MustCompile(`^(?:[-+]?0b[0-1_]+|[-+]?0[0-7_]+|[-+]?(?:0|[1-9][0-9_]*)` +
		`|[-+]?0x[0-9a-fA-F_]+|[-+]?[1-9][0-9_]*(?::[0-5]?[0-9])+)$`)
	yamlTime = regexp.MustCompile(`^(?:[0-9]{4}-[0-9]{2}-[0-9]{2}` +
		`|[0-9]{4}-[0-9][0-9]?-[0-9][0-9]?(?:[Tt]|[ \t]+)[0-9][0-9]?:[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?` +
		`(?:[ \t]*(?:Z|[-+][0-9][0-9]?(?::[0-9][0-9])?))?)$`)
	// yamlPlainFloat is what else float() reads, for scalars tagged !!float.
	yamlPlainFloat = regexp.MustCompile(`^[-+]?[0-9]+(?:\.[0-9]*)?(?:[eE][-+]?[0-9]+)?$`)
)

// resolveScalar gives the tag of a plain scalar.
func resolveScalar(text string) string {
	switch {
	case text == "" || text == "~" || text == "null" || text == "Null" || text == "NULL":
		return tagNull
	case text == "<<":
		return tagMerge
	case text == "=":
		return tagValue
	case yamlBool.MatchString(text):
		return tagBool
	case yamlFloat.MatchString(text):
		return tagFloat
	case yamlInt.MatchString(text):
		return tagInt
	case yamlTime.MatchString(text):
		return tagTime
	}
	return tagStr
}

// builder is PyYAML's SafeConstructor.
type builder struct {
	built map[*yamlNode]graph.Value // an alias gives the same object
	queue []func()
}

func (b *builder) build(n *yamlNode) graph.Value {
	if v, ok := b.built[n]; ok {
		return v
	}
	v := b.make(n)
	b.built[n] = v
	return v
}

func (b *builder) make(n *yamlNode) graph.Value {
	switch n.tag {
	case tagNull:
		scalarText(n)
		return nil
	case tagStr:
		return graph.Str(scalarText(n))
	case tagBool:
		switch text := strings.ToLower(scalarText(n)); text {
		case "yes", "true", "on":
			return graph.Bool(true)
		case "no", "false", "off":
			return graph.Bool(false)
		}
		failYAML("", nil, &n.start, "%s is not a boolean", quoted(n.text))
	case tagInt:
		return yamlIntValue(n)
	case tagFloat:
		return yamlFloatValue(n)
	case tagSeq:
		list := graph.NewList()
		b.queue = append(b.queue, func() {
			if n.kind != sequenceNode {
				failYAML("", nil, &n.start, "expected a sequence node, but found %s", n.kind)
			}
			for _, item := range n.items {
				list.Append(b.build(item))
			}
		})
		return list
	case tagMap:
		d := &graph.Dict{}
		b.queue = append(b.queue, func() { b.fillDict(d, n) })
		return d
	case tagTime, yamlTag + "binary", yamlTag + "set", yamlTag + "omap", yamlTag + "pairs":
		what := "a value of type " + strings.TrimPrefix(n.tag, yamlTag)
		if n.kind == scalarNode {
			what += fmt.Sprintf(" (%.40s); put it in quotes to make it a text", quoted(n.text))
		}
		unsupportedYAML(n.start, "%s", what)
	}
	failYAML("", nil, &n.start, "could not determine a constructor for the tag %s", quoted(n.tag))
	return nil
}

func scalarText(n *yamlNode) string {
	if n.kind == mappingNode {
		for _, p := range n.pairs {
			if p[0].tag == tagValue {
				return scalarText(p[1])
			}
		}
	}
	if n.kind != scalarNode {
		failYAML("", nil, &n.start, "expected a scalar node, but found %s", n.kind)
	}
	return n.text
}

func (b *builder) fillDict(d *graph.Dict, n *yamlNode) {
	if n.kind != mappingNode {
		failYAML("", nil, &n.start, "expected a mapping node, but found %s", n.kind)
	}
	flatten(n)
	for _, p := range n.pairs {
		switch key := b.build(p[0]).(type) {
		case graph.Str:
			d.Set(string(key), b.build(p[1]))
		case *graph.List, *graph.Dict:
			failYAML("while constructing a mapping", &n.start, &p[0].start, "found unhashable key")
		default:
			unsupportedYAML(p[0].start, "the mapping key %s, which YAML reads as %s and not as a text; put it in quotes",
				p[0].text, graph.PyRepr(key))
		}
	}
}

// flatten is flatten_mapping: it puts the pairs of the mappings under "<<" in
// front, so that the mapping's own win.
func flatten(n *yamlNode) {
	var merged, own [][2]*yamlNode
	const context = "while constructing a mapping"
	for _, p := range n.pairs {
		key, value := p[0], p[1]
		switch key.tag {
		case tagMerge:
			switch value.kind {
			case mappingNode:
				flatten(value)
				merged = append(merged, value.pairs...)
			case sequenceNode:
				var parts [][][2]*yamlNode
				for _, item := range value.items {
					if item.kind != mappingNode {
						failYAML(context, &n.start, &item.start, "expected a mapping for merging, but found %s", item.kind)
					}
					flatten(item)
					parts = append(parts, item.pairs)
				}
				for _, part := range slices.Backward(parts) { // the first one wins
					merged = append(merged, part...)
				}
			case scalarNode:
				failYAML(context, &n.start, &value.start,
					"expected a mapping or list of mappings for merging, but found %s", value.kind)
			}
			continue
		case tagValue:
			key.tag = tagStr
		}
		own = append(own, p)
	}
	n.pairs = append(merged, own...)
}

func yamlIntValue(n *yamlNode) graph.Value {
	text := scalarText(n)
	if !yamlInt.MatchString(text) { // a text tagged !!int
		unsupportedYAML(n.start, "the integer %s", quoted(text))
	}
	digits := strings.ReplaceAll(text, "_", "")
	negative := digits[0] == '-'
	digits = strings.TrimLeft(digits, "+-")
	total, ok := new(big.Int), true
	switch {
	case strings.HasPrefix(digits, "0b"):
		_, ok = total.SetString(digits[2:], 2)
	case strings.HasPrefix(digits, "0x"):
		_, ok = total.SetString(digits[2:], 16)
	case digits[0] == '0':
		_, ok = total.SetString(digits, 8)
	default:
		for _, part := range strings.Split(digits, ":") { // base 60
			value, valid := new(big.Int).SetString(part, 10)
			if !valid {
				ok = false
				break
			}
			total.Mul(total, big.NewInt(60)).Add(total, value)
		}
	}
	if !ok {
		failYAML("", nil, &n.start, "%s is not an integer", quoted(text))
	}
	if negative {
		total.Neg(total)
	}
	if total.IsInt64() {
		return graph.Int(total.Int64())
	}
	v := &graph.BigInt{}
	v.Set(total)
	return v
}

func yamlFloatValue(n *yamlNode) graph.Value {
	text := scalarText(n)
	if !yamlFloat.MatchString(text) && !yamlPlainFloat.MatchString(text) {
		unsupportedYAML(n.start, "the number %s", quoted(text))
	}
	digits := strings.ToLower(strings.ReplaceAll(text, "_", ""))
	sign := 1.0
	if digits[0] == '-' {
		sign = -1
	}
	digits = strings.TrimLeft(digits, "+-")
	if strings.HasPrefix(digits, ".inf") || digits == ".nan" {
		digits = digits[1:]
	}
	parts := strings.Split(digits, ":") // base 60, the last part first
	total, base := 0.0, 1.0
	for i, part := range slices.Backward(parts) {
		value, err := strconv.ParseFloat(part, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			failYAML("", nil, &n.start, "%s is not a number", quoted(text))
		}
		if i == len(parts)-1 {
			total = value
		} else {
			total += float64(value * base)
		}
		base *= 60
	}
	return graph.Float(sign * total)
}
