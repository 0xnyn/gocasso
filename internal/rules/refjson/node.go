package refjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Kind is the JSON type of a Node.
type Kind int

// The kinds of Node.
const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Node is a JSON value that keeps the order of object keys.
type Node struct {
	Kind Kind
	// Text is a String's value, or a Number or Bool as written.
	Text    string
	Items   []*Node  // of an Array
	Members []Member // of an Object
}

// Member is one key of an object.
type Member struct {
	Key   string
	Value *Node
}

// Get returns the value of an object's key, or nil.
func (n *Node) Get(key string) *Node {
	for _, m := range n.Members {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

// Parse reads one JSON document. A repeated key is an error.
func Parse(data []byte) (*Node, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := parse(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("text after the JSON document")
	}
	return n, nil
}

func parse(dec *json.Decoder) (*Node, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch v := token.(type) {
	case nil:
		return &Node{Kind: Null}, nil
	case bool:
		return boolNode(v), nil
	case json.Number:
		return &Node{Kind: Number, Text: v.String()}, nil
	case string:
		return stringNode(v), nil
	case json.Delim:
		if v == '[' {
			return parseArray(dec)
		}
		return parseObject(dec)
	}
	return nil, fmt.Errorf("unexpected token %v", token)
}

func parseArray(dec *json.Decoder) (*Node, error) {
	n := &Node{Kind: Array}
	for dec.More() {
		item, err := parse(dec)
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, item)
	}
	_, err := dec.Token()
	return n, err
}

func parseObject(dec *json.Decoder) (*Node, error) {
	n := &Node{Kind: Object}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return nil, fmt.Errorf("bad or repeated key %v", token)
		}
		seen[key] = true
		value, err := parse(dec)
		if err != nil {
			return nil, err
		}
		n.Members = append(n.Members, Member{key, value})
	}
	_, err := dec.Token()
	return n, err
}

// Format writes the document as dumpconfig.py does: Python's json.dumps with
// indent=1 and ensure_ascii=False, and a final newline.
func (n *Node) Format() []byte {
	var b bytes.Buffer
	n.write(&b, "\n")
	b.WriteByte('\n')
	return b.Bytes()
}

// Compact writes the value on one line.
func (n *Node) Compact() string {
	var b bytes.Buffer
	n.write(&b, "")
	return b.String()
}

// write puts the value at the given line start: a newline and the indent, or
// nothing for a compact value.
func (n *Node) write(b *bytes.Buffer, start string) {
	inner := start
	separator, colon := ", ", ": "
	if start != "" {
		inner, separator = start+" ", ","
	}
	switch n.Kind {
	case Null:
		b.WriteString("null")
	case Bool, Number:
		b.WriteString(n.Text)
	case String:
		quote(b, n.Text)
	case Array:
		if len(n.Items) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, item := range n.Items {
			if i > 0 {
				b.WriteString(separator)
			}
			b.WriteString(inner)
			item.write(b, inner)
		}
		b.WriteString(start + "]")
	case Object:
		if len(n.Members) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		for i, m := range n.Members {
			if i > 0 {
				b.WriteString(separator)
			}
			b.WriteString(inner)
			quote(b, m.Key)
			b.WriteString(colon)
			m.Value.write(b, inner)
		}
		b.WriteString(start + "}")
	}
}

// quote escapes what Python's json module does, and nothing else.
func quote(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		if i := strings.IndexRune("\"\\\n\r\t\b\f", r); i >= 0 {
			b.WriteByte('\\')
			b.WriteByte(`"\nrtbf`[i])
		} else if r < 0x20 {
			fmt.Fprintf(b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

func stringNode(s string) *Node { return &Node{Kind: String, Text: s} }

func boolNode(v bool) *Node {
	if v {
		return &Node{Kind: Bool, Text: "true"}
	}
	return &Node{Kind: Bool, Text: "false"}
}
