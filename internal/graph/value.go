package graph

import (
	"iter"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// Value is a loosely typed metadata value, as Python's json module produces
// them. It is one of
//
//	nil      None (also what a missing key reads as, like dict.get)
//	Bool     bool
//	Int      int that fits 64 bits
//	*BigInt  any other int
//	Float    float
//	Str      str
//	*List    list
//	*Dict    dict with string keys
//	*Set     set
//
// *List, *Dict and *Set are references, as in Python: storing one in two places
// shares it. Use [DeepCopy] where the reference uses copy.deepcopy. Never store
// a typed nil pointer; None is the nil interface.
//
// The set of types is closed, so that a plain Go string or int cannot be stored
// by mistake and then compare unequal to a decoded one.
type Value interface{ isValue() }

type (
	// Bool is a Python bool.
	Bool bool
	// Int is a Python int in the range of int64.
	Int int64
	// Float is a Python float.
	Float float64
	// Str is a Python str.
	Str string
	// BigInt is a Python int outside the range of int64.
	BigInt struct{ big.Int }
	// List is a Python list.
	List struct{ Items []Value }
	// Dict is a Python dict with string keys.
	Dict struct{ Map[Value] }
	// Set is a Python set or frozenset. The reference's sets have no order;
	// here iteration follows insertion, so results are reproducible.
	Set struct {
		items []Value
		// index has the [setKey] of each item that has one. It is made by Add for
		// larger sets, never by a reader, and is nil if it is not up to date.
		index map[string]bool
	}
)

func (Bool) isValue()    {}
func (Int) isValue()     {}
func (Float) isValue()   {}
func (Str) isValue()     {}
func (*BigInt) isValue() {}
func (*List) isValue()   {}
func (*Dict) isValue()   {}
func (*Set) isValue()    {}

// NewList returns a list of the given items.
func NewList(items ...Value) *List { return &List{Items: items} }

// NewStrList returns a list of strings.
func NewStrList(items ...string) *List {
	l := &List{Items: make([]Value, len(items))}
	for i, s := range items {
		l.Items[i] = Str(s)
	}
	return l
}

// Append adds items at the end.
func (l *List) Append(items ...Value) { l.Items = append(l.Items, items...) }

// Contains reports whether an item equals v, like Python's in.
func (l *List) Contains(v Value) bool {
	return l != nil && slices.ContainsFunc(l.Items, func(x Value) bool { return PyEqual(x, v) })
}

// GetStr returns the value of key if it is a string.
func (d *Dict) GetStr(key string) (string, bool) {
	s, ok := d.Get(key).(Str)
	return string(s), ok
}

// GetDict returns the value of key if it is a dict, else nil.
func (d *Dict) GetDict(key string) *Dict {
	v, _ := d.Get(key).(*Dict)
	return v
}

// GetList returns the value of key if it is a list, else nil.
func (d *Dict) GetList(key string) *List {
	v, _ := d.Get(key).(*List)
	return v
}

// The methods below repeat those of [Map] so that a nil *Dict can be read.

func (d *Dict) entriesOf() *Map[Value] {
	if d == nil {
		return nil
	}
	return &d.Map
}

// Get returns the value of key, or None, like dict.get(key).
func (d *Dict) Get(key string) Value { return d.entriesOf().Get(key) }

// Lookup returns the value of key and whether it is present.
func (d *Dict) Lookup(key string) (Value, bool) { return d.entriesOf().Lookup(key) }

// Has reports whether key is present.
func (d *Dict) Has(key string) bool { return d.entriesOf().Has(key) }

// Len returns the number of keys.
func (d *Dict) Len() int { return d.entriesOf().Len() }

// Keys returns the keys in order, as a new slice.
func (d *Dict) Keys() []string { return d.entriesOf().Keys() }

// All iterates in insertion order; see [Map.All].
func (d *Dict) All() iter.Seq2[string, Value] { return d.entriesOf().All() }

// NewSet returns a set of the given items.
func NewSet(items ...Value) *Set {
	s := &Set{}
	for _, v := range items {
		s.Add(v)
	}
	return s
}

// Add puts v in the set unless an equal item is there.
func (s *Set) Add(v Value) {
	if s.index == nil && len(s.items) >= indexedSet {
		s.index = make(map[string]bool, 2*len(s.items))
		for _, x := range s.items {
			if key, ok := setKey(x); ok {
				s.index[key] = true
			}
		}
	}
	if s.Has(v) {
		return
	}
	s.items = append(s.items, v)
	if key, ok := setKey(v); ok && s.index != nil {
		s.index[key] = true
	}
}

// indexedSet is the size from which a set has an index.
const indexedSet = 32

// setKey is a text that is the same for equal items: for strings, and for sets of
// strings such as pairs of nodes. Items without one are never equal to such.
func setKey(v Value) (string, bool) {
	switch v := v.(type) {
	case Str:
		return "s" + string(v), true
	case *Set:
		texts := make([]string, len(v.items))
		for i, x := range v.items {
			s, ok := x.(Str)
			if !ok {
				return "", false
			}
			texts[i] = strconv.Itoa(len(s)) + ":" + string(s)
		}
		slices.Sort(texts)
		return "{" + strings.Join(texts, ""), true
	}
	return "", false
}

// Has reports whether an equal item is in the set.
func (s *Set) Has(v Value) bool {
	if s != nil && s.index != nil {
		if key, ok := setKey(v); ok {
			return s.index[key]
		}
	}
	return s != nil && slices.ContainsFunc(s.items, func(x Value) bool { return PyEqual(x, v) })
}

// Remove takes v out of the set and reports whether it was there.
func (s *Set) Remove(v Value) bool {
	for i, x := range s.items {
		if PyEqual(x, v) {
			s.items = slices.Delete(s.items, i, i+1)
			s.index = nil
			return true
		}
	}
	return false
}

// Len returns the number of items.
func (s *Set) Len() int {
	if s == nil {
		return 0
	}
	return len(s.items)
}

// Items returns the items in insertion order, as a new slice.
func (s *Set) Items() []Value {
	if s == nil {
		return nil
	}
	return slices.Clone(s.items)
}

// DeepCopy copies v and everything in it, like copy.deepcopy, except that a
// container reachable twice becomes two containers.
func DeepCopy(v Value) Value {
	switch v := v.(type) {
	case *BigInt:
		c := &BigInt{}
		c.Set(&v.Int)
		return c
	case *List:
		c := &List{Items: make([]Value, len(v.Items))}
		for i, x := range v.Items {
			c.Items[i] = DeepCopy(x)
		}
		return c
	case *Dict:
		return v.DeepCopy()
	case *Set:
		c := &Set{items: make([]Value, len(v.items))}
		for i, x := range v.items {
			c.items[i] = DeepCopy(x)
		}
		return c
	default: // the scalar types are immutable
		return v
	}
}

// DeepCopy copies the dict and everything in it. The copy of nil is nil.
func (d *Dict) DeepCopy() *Dict {
	if d == nil {
		return nil
	}
	c := &Dict{}
	for k, x := range d.All() {
		c.Set(k, DeepCopy(x))
	}
	return c
}

// Truthy is Python's bool(v): false for None, False, zero, and anything empty.
func Truthy(v Value) bool {
	switch v := v.(type) {
	case nil:
		return false
	case Bool:
		return bool(v)
	case Int:
		return v != 0
	case Float:
		return v != 0
	case Str:
		return v != ""
	case *BigInt:
		return v.Sign() != 0
	case *List:
		return len(v.Items) > 0
	case *Dict:
		return v.Len() > 0
	case *Set:
		return v.Len() > 0
	default:
		return true
	}
}

// PyEqual is Python's a == b. Numbers compare by value whatever their type, so
// True == 1 == 1.0; dicts and sets compare without regard to order.
func PyEqual(a, b Value) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case Str:
		s, ok := b.(Str)
		return ok && a == s
	case *List:
		l, ok := b.(*List)
		return ok && slices.EqualFunc(a.Items, l.Items, PyEqual)
	case *Dict:
		d, ok := b.(*Dict)
		if !ok || a.Len() != d.Len() {
			return false
		}
		for k, x := range a.All() {
			y, ok := d.Lookup(k)
			if !ok || !PyEqual(x, y) {
				return false
			}
		}
		return true
	case *Set:
		s, ok := b.(*Set)
		if !ok || a.Len() != s.Len() {
			return false
		}
		return !slices.ContainsFunc(a.items, func(x Value) bool { return !s.Has(x) })
	default:
		return numbersEqual(a, b)
	}
}

func numbersEqual(a, b Value) bool {
	x, okX := number(a)
	y, okY := number(b)
	if !okX || !okY {
		// Infinity equals itself; NaN equals nothing.
		f, okF := a.(Float)
		g, okG := b.(Float)
		return okF && okG && f == g
	}
	return x.Cmp(y) == 0
}

// number returns the exact value of a finite number.
func number(v Value) (*big.Rat, bool) {
	switch v := v.(type) {
	case Bool:
		if v {
			return big.NewRat(1, 1), true
		}
		return new(big.Rat), true
	case Int:
		return new(big.Rat).SetInt64(int64(v)), true
	case *BigInt:
		return new(big.Rat).SetInt(&v.Int), true
	case Float:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, false
		}
		return new(big.Rat).SetFloat64(float64(v)), true
	default:
		return nil, false
	}
}

// parseInt converts a decimal integer of any size.
func parseInt(s string) (Value, bool) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return Int(n), true
	}
	b := &BigInt{}
	if _, ok := b.SetString(s, 10); !ok {
		return nil, false
	}
	return b, true
}

// Hidden is the text that stands for a value that is not to be seen. What draws or
// compares values must not take two of them for the same value.
const Hidden = "(sensitive)"
