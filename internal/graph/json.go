package graph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// setMarker is how the oracle writes a Python set: {"$set": [...]}.
const setMarker = "$set"

// DecodeJSON reads one JSON document, keeping the order of object keys and the
// difference between 1 and 1.0. As in Python, the last of several equal keys
// wins, at the position of the first.
//
// It is built on encoding/json's token stream, which gives the order and the
// number text that this needs; a map- or struct-based decode loses both. Two
// things Python accepts are different here: NaN and Infinity are errors, and an
// unpaired surrogate escape becomes U+FFFD.
func DecodeJSON(data []byte) (Value, error) { return (&decoder{}).decode(data) }

// RepeatedKey is a key that an object of a JSON document has more than once.
type RepeatedKey struct {
	// Object is the key of that object in the one around it, "" for the document
	// itself and for items of a list.
	Object, Key string
}

// DecodeJSONKeys is DecodeJSON that also returns the keys that are repeated, each
// once for each object. All but the last value of such a key are lost, which in a
// file written by hand is a mistake.
func DecodeJSONKeys(data []byte) (Value, []RepeatedKey, error) {
	d := decoder{notes: true}
	v, err := d.decode(data)
	return v, d.repeated, err
}

// DecodeDump is DecodeJSON for the oracle's dumps, in which {"$set": [...]}
// stands for a Python set.
func DecodeDump(data []byte) (Value, error) { return (&decoder{sets: true}).decode(data) }

type decoder struct {
	*json.Decoder
	sets     bool // read {"$set": [...]}
	notes    bool // fill in repeated
	repeated []RepeatedKey
}

func (d *decoder) decode(data []byte) (Value, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("decode JSON: not valid UTF-8")
	}
	// Checked up front because the token stream alone is lenient about some
	// mistakes, and this error has an offset.
	var raw json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			before := data[:min(max(syntax.Offset, 0), int64(len(data)))]
			return nil, fmt.Errorf("decode JSON: line %d: %w", 1+bytes.Count(before, []byte("\n")), err)
		}
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	d.Decoder = json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := d.value("")
	if err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	return v, nil
}

// value reads what comes next; within is the key that it is the value of.
func (d *decoder) value(within string) (Value, error) {
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t := token.(type) {
	case nil:
		return nil, nil
	case bool:
		return Bool(t), nil
	case string:
		return Str(t), nil
	case json.Number:
		return decodeNumber(t.String())
	case json.Delim:
		if t == '[' {
			return d.list()
		}
		return d.dict(within)
	default:
		return nil, fmt.Errorf("unexpected token %v", token)
	}
}

func decodeNumber(s string) (Value, error) {
	if !strings.ContainsAny(s, ".eE") {
		if v, ok := parseInt(s); ok {
			return v, nil
		}
		return nil, fmt.Errorf("bad number %q", s)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(f, 0) { // Python reads 1e999 as infinity
		return nil, err
	}
	return Float(f), nil
}

func (d *decoder) list() (Value, error) {
	l := &List{Items: []Value{}}
	for d.More() {
		v, err := d.value("")
		if err != nil {
			return nil, err
		}
		l.Append(v)
	}
	_, err := d.Token()
	return l, err
}

func (d *decoder) dict(within string) (Value, error) {
	dict := &Dict{}
	var again map[string]bool
	if d.notes {
		again = map[string]bool{}
	}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected key %v", token)
		}
		v, err := d.value(key)
		if err != nil {
			return nil, err
		}
		if d.notes && dict.Has(key) && !again[key] {
			again[key] = true
			d.repeated = append(d.repeated, RepeatedKey{within, key})
		}
		dict.Set(key, v)
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if d.sets && dict.Len() == 1 {
		if l := dict.GetList(setMarker); l != nil {
			return &Set{items: l.Items}, nil // distinct already: it was a set
		}
	}
	return dict, nil
}

// JSONFormat selects one of the layouts Python's json.dump can produce.
type JSONFormat struct {
	Indent   int  // spaces per level; 0 writes everything on one line
	Compact  bool // without Indent: no spaces after "," and ":"
	SortKeys bool // sort_keys=True
	Unicode  bool // ensure_ascii=False: write non-ASCII characters as they are
}

// EncodeJSON writes v as Python's json.dumps does with the same options. A set
// is written as {"$set": [...]}, sorted, as the oracle does.
func EncodeJSON(v Value, f JSONFormat) []byte {
	e := jsonEncoder{JSONFormat: f}
	e.value(v, 0)
	return e.buf
}

type jsonEncoder struct {
	JSONFormat
	buf []byte
}

func (e *jsonEncoder) value(v Value, depth int) {
	switch v := v.(type) {
	case nil:
		e.buf = append(e.buf, "null"...)
	case Bool:
		e.buf = strconv.AppendBool(e.buf, bool(v))
	case Int:
		e.buf = strconv.AppendInt(e.buf, int64(v), 10)
	case *BigInt:
		e.buf = append(e.buf, v.String()...)
	case Float:
		e.buf = append(e.buf, floatRepr(float64(v), "Infinity", "NaN")...)
	case Str:
		e.string(string(v))
	case *List:
		e.container('[', ']', len(v.Items), depth, func(i int) {
			e.value(v.Items[i], depth+1)
		})
	case *Dict:
		keys := v.Keys()
		if e.SortKeys {
			slices.Sort(keys)
		}
		e.container('{', '}', len(keys), depth, func(i int) {
			e.string(keys[i])
			e.buf = append(e.buf, ':')
			if !e.Compact {
				e.buf = append(e.buf, ' ')
			}
			e.value(v.Get(keys[i]), depth+1)
		})
	case *Set:
		marked := &Dict{}
		marked.Set(setMarker, sortedItems(v))
		e.value(marked, depth)
	}
}

// sortedItems orders a set the way the oracle does: by compact JSON text.
func sortedItems(s *Set) *List {
	text := func(v Value) string {
		return string(EncodeJSON(v, JSONFormat{Compact: true, Unicode: true}))
	}
	items := s.Items()
	slices.SortFunc(items, func(a, b Value) int { return strings.Compare(text(a), text(b)) })
	return &List{Items: items}
}

func (e *jsonEncoder) container(open, end byte, n, depth int, item func(int)) {
	e.buf = append(e.buf, open)
	for i := range n {
		if i > 0 {
			e.buf = append(e.buf, ',')
			if e.Indent == 0 && !e.Compact {
				e.buf = append(e.buf, ' ')
			}
		}
		e.newline(depth + 1)
		item(i)
	}
	if n > 0 {
		e.newline(depth)
	}
	e.buf = append(e.buf, end)
}

func (e *jsonEncoder) newline(depth int) {
	if e.Indent == 0 {
		return
	}
	e.buf = append(e.buf, '\n')
	for range depth * e.Indent {
		e.buf = append(e.buf, ' ')
	}
}

func (e *jsonEncoder) string(s string) {
	e.buf = append(e.buf, '"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			e.buf = append(e.buf, '\\', byte(r))
		case r == '\n':
			e.buf = append(e.buf, `\n`...)
		case r == '\r':
			e.buf = append(e.buf, `\r`...)
		case r == '\t':
			e.buf = append(e.buf, `\t`...)
		case r == '\b':
			e.buf = append(e.buf, `\b`...)
		case r == '\f':
			e.buf = append(e.buf, `\f`...)
		case r >= ' ' && (r < 0x7f || e.Unicode):
			e.buf = utf8.AppendRune(e.buf, r)
		case r <= 0xffff:
			e.buf = fmt.Appendf(e.buf, `\u%04x`, r)
		default:
			r -= 0x10000
			e.buf = fmt.Appendf(e.buf, `\u%04x\u%04x`, 0xd800+r>>10, 0xdc00+r&0x3ff)
		}
	}
	e.buf = append(e.buf, '"')
}
