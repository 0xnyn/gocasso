package graph

import "iter"

// Map is a string-keyed map that remembers insertion order, with the semantics
// of a Python dict: setting an existing key keeps its position, and a key that
// is deleted and set again goes to the end.
//
// The zero value is an empty map ready for use. Reading a nil *Map is allowed
// and finds nothing. Like a Python dict, a *Map is a reference: copying the
// pointer shares the content.
type Map[V any] struct {
	entries []*mapEntry[V]
	index   map[string]*mapEntry[V]
}

type mapEntry[V any] struct {
	key     string
	value   V
	deleted bool
}

// Len returns the number of keys.
func (m *Map[V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.index)
}

// Lookup returns the value of key and whether it is present.
func (m *Map[V]) Lookup(key string) (V, bool) {
	if m != nil {
		if e, ok := m.index[key]; ok {
			return e.value, true
		}
	}
	var zero V
	return zero, false
}

// Get returns the value of key, or the zero value, like dict.get(key).
func (m *Map[V]) Get(key string) V {
	v, _ := m.Lookup(key)
	return v
}

// Has reports whether key is present.
func (m *Map[V]) Has(key string) bool {
	_, ok := m.Lookup(key)
	return ok
}

// Set stores value under key.
func (m *Map[V]) Set(key string, value V) {
	if e, ok := m.index[key]; ok {
		e.value = value
		return
	}
	if m.index == nil {
		m.index = make(map[string]*mapEntry[V])
	}
	e := &mapEntry[V]{key: key, value: value}
	m.index[key] = e
	m.entries = append(m.entries, e)
}

// SetDefault returns the value of key, first setting it to value if absent,
// like dict.setdefault.
func (m *Map[V]) SetDefault(key string, value V) V {
	if v, ok := m.Lookup(key); ok {
		return v
	}
	m.Set(key, value)
	return value
}

// Delete removes key and reports whether it was present.
func (m *Map[V]) Delete(key string) bool {
	_, ok := m.Pop(key)
	return ok
}

// Pop removes key and returns the value it had.
func (m *Map[V]) Pop(key string) (V, bool) {
	var zero V
	if m == nil {
		return zero, false
	}
	e, ok := m.index[key]
	if !ok {
		return zero, false
	}
	e.deleted = true
	delete(m.index, key)
	if len(m.entries) > 16 && len(m.entries) > 2*len(m.index) {
		m.compact()
	}
	return e.value, true
}

// compact drops deleted entries. It builds a new slice, so that a running
// iteration, which holds the old one, is not disturbed.
func (m *Map[V]) compact() {
	live := make([]*mapEntry[V], 0, len(m.index))
	for _, e := range m.entries {
		if !e.deleted {
			live = append(live, e)
		}
	}
	m.entries = live
}

// Keys returns the keys in order, as a new slice.
func (m *Map[V]) Keys() []string {
	keys := make([]string, 0, m.Len())
	for k := range m.All() {
		keys = append(keys, k)
	}
	return keys
}

// All iterates in insertion order. The map may be changed meanwhile: keys added
// during the iteration are not visited, and keys deleted before their turn are
// skipped. (Python raises an error in both cases, so ported code that iterates
// over list(d) can use All directly, except that a deleted key would still be
// in that list.)
func (m *Map[V]) All() iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		if m == nil {
			return
		}
		for _, e := range m.entries {
			if !e.deleted && !yield(e.key, e.value) {
				return
			}
		}
	}
}
