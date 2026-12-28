package drawio

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// maxDepth is more nesting than any editor writes.
const maxDepth = 200

// element is a piece of an XML document that remembers its bytes, so that what
// a merge does not change is written back as it was read: attributes and
// elements we do not know, their order, quotes and white space.
type element struct {
	name     string // empty for text, comments and the like
	raw      []byte // the start tag, or the text
	end      []byte // the end tag; empty if the start tag is <a/>
	children []*element
	attrs    []attribute
	changed  bool // write the start tag from attrs instead of raw
}

type attribute struct{ name, value string }

// parseXML reads a document. The result has no name and contains everything.
func parseXML(data []byte) (*element, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	doc := &element{}
	open := []*element{doc}
	for {
		from := dec.InputOffset()
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return doc, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read XML: %w", err)
		}
		raw := data[from:dec.InputOffset()]
		top := open[len(open)-1]
		switch token := token.(type) {
		case xml.StartElement:
			if len(open) > maxDepth {
				return nil, errors.New("read XML: elements are nested too deeply")
			}
			e := &element{raw: raw, name: tagName(raw)}
			names := attributeNames(raw)
			if len(names) != len(token.Attr) {
				return nil, fmt.Errorf("read XML: cannot read the attributes of <%s>", e.name)
			}
			for i, a := range token.Attr {
				e.attrs = append(e.attrs, attribute{names[i], a.Value})
			}
			top.children = append(top.children, e)
			open = append(open, e)
		case xml.EndElement:
			top.end = raw // empty for <a/>
			open = open[:len(open)-1]
		default:
			top.children = append(top.children, &element{raw: raw})
		}
	}
}

func tagName(raw []byte) string {
	s := string(raw[1:])
	if i := strings.IndexAny(s, " \t\r\n/>"); i >= 0 {
		s = s[:i]
	}
	return s
}

// attributeNames lists the names in a start tag as written, with prefixes. The
// tag is known to be well formed.
func attributeNames(raw []byte) []string {
	s := string(raw)
	s = s[1+len(tagName(raw)):]
	var names []string
	for {
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			return names
		}
		names = append(names, strings.TrimSpace(s[:eq]))
		s = strings.TrimLeft(s[eq+1:], " \t\r\n")
		if s == "" {
			return names
		}
		end := strings.IndexByte(s[1:], s[0])
		if end < 0 {
			return names
		}
		s = s[end+2:]
	}
}

func (e *element) write(b *bytes.Buffer) {
	if e.name == "" {
		b.Write(e.raw)
		for _, c := range e.children {
			c.write(b)
		}
		return
	}
	empty := len(e.end) == 0 && len(e.children) == 0
	switch {
	case !e.changed && (empty || len(e.end) > 0):
		b.Write(e.raw)
	default:
		b.WriteString("<" + e.name)
		for _, a := range e.attrs {
			b.WriteString(" " + a.name + `="`)
			_ = xml.EscapeText(b, []byte(a.value)) // a buffer does not fail
			b.WriteString(`"`)
		}
		if empty {
			b.WriteString("/")
		}
		b.WriteString(">")
	}
	for _, c := range e.children {
		c.write(b)
	}
	if len(e.end) > 0 {
		b.Write(e.end)
	} else if !empty {
		b.WriteString("</" + e.name + ">")
	}
}

func (e *element) bytes() []byte {
	b := &bytes.Buffer{}
	e.write(b)
	return b.Bytes()
}

func (e *element) attr(name string) string {
	for _, a := range e.attrs {
		if a.name == name {
			return a.value
		}
	}
	return ""
}

// set changes an attribute, if it has another value. A missing attribute is
// the same as an empty one, as it is for draw.io.
func (e *element) set(name, value string) {
	if e.attr(name) == value {
		return
	}
	e.changed = true
	for i := range e.attrs {
		if e.attrs[i].name == name {
			e.attrs[i].value = value
			return
		}
	}
	e.attrs = append(e.attrs, attribute{name, value})
}

func (e *element) unset(name string) {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			e.attrs = append(e.attrs[:i:i], e.attrs[i+1:]...)
			e.changed = true
			return
		}
	}
}

// find returns the first child with one of the names, or nil.
func (e *element) find(names ...string) *element {
	for _, c := range e.children {
		for _, name := range names {
			if c.name == name {
				return c
			}
		}
	}
	return nil
}

// findAs returns the child that has a role in a geometry, or nil.
func (e *element) findAs(name, as string) *element {
	for _, c := range e.children {
		if c.name == name && c.attr("as") == as {
			return c
		}
	}
	return nil
}

func (e *element) blank() bool { return e.name == "" && len(bytes.TrimSpace(e.raw)) == 0 }

// insert adds a child after another one, or first if that is nil, on a line of
// its own if its neighbours are.
func (e *element) insert(child, after *element) {
	at, space := 0, []byte(nil)
	for i, c := range e.children {
		if c.blank() && space == nil {
			space = c.raw
		}
		if c == after {
			at = i + 1
		}
	}
	add := []*element{child}
	if space != nil {
		add = []*element{{raw: space}, child}
	}
	rest := append(add, e.children[at:]...)
	e.children = append(e.children[:at:at], rest...)
}

// remove takes out a child and the white space before it.
func (e *element) remove(child *element) {
	for i, c := range e.children {
		if c != child {
			continue
		}
		from := i
		if i > 0 && e.children[i-1].blank() {
			from--
		}
		e.children = append(e.children[:from:from], e.children[i+1:]...)
		return
	}
}
