package annot

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Warn receives the warnings of a function, one call each. It may be nil.
type Warn func(message string)

func (w Warn) say(format string, args ...any) {
	if w != nil {
		w(fmt.Sprintf(format, args...))
	}
}

// InvalidError is the reference's TerravisionError: something the user wrote
// cannot be used. The message is meant for them.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

// thrown carries an error up to the nearest catch. The reference reads loosely
// typed input everywhere, and any access may raise; this keeps the port as
// readable as the original. It never leaves the package.
type thrown struct{ err error }

// raise stops with an error where Python raises an exception of its own.
func raise(format string, args ...any) { panic(thrown{fmt.Errorf(format, args...)}) }

// refuse stops with an [*InvalidError].
func refuse(format string, args ...any) {
	panic(thrown{&InvalidError{Message: fmt.Sprintf(format, args...)}})
}

// catch, deferred, turns what raise and refuse threw into *err.
func catch(err *error) {
	switch r := recover().(type) {
	case nil:
	case thrown:
		*err = r.err
	default:
		panic(r)
	}
}

// short is a value as it appears in an error message.
func short(v graph.Value) string { return fmt.Sprintf("%.80s", graph.PyRepr(v)) }

// dictOf is v where Python calls a dict method on it.
func dictOf(v graph.Value, what string) *graph.Dict {
	d, ok := v.(*graph.Dict)
	if !ok {
		raise("%s must be a mapping, not %s", what, short(v))
	}
	return d
}

// dictOr is "v or {}" where Python calls a dict method on it.
func dictOr(v graph.Value, what string) *graph.Dict {
	if !graph.Truthy(v) {
		return nil
	}
	return dictOf(v, what)
}

// items is what "for x in v" visits.
func items(v graph.Value, what string) []graph.Value {
	switch v := v.(type) {
	case *graph.List:
		return v.Items
	case *graph.Set:
		return v.Items()
	case *graph.Dict:
		return graph.NewStrList(v.Keys()...).Items
	case graph.Str:
		var chars []graph.Value
		for _, r := range string(v) {
			chars = append(chars, graph.Str(string(r)))
		}
		return chars
	}
	raise("%s must be a list, not %s", what, short(v))
	return nil
}

// itemsOr is what "for x in v or []" visits.
func itemsOr(v graph.Value, what string) []graph.Value {
	if !graph.Truthy(v) {
		return nil
	}
	return items(v, what)
}

// strOf is v where only a string can go on.
func strOf(v graph.Value, what string) string {
	s, ok := v.(graph.Str)
	if !ok {
		raise("%s must be a string, not %s", what, short(v))
	}
	return string(s)
}

// firstKey is next(iter(d)).
func firstKey(d *graph.Dict, what string) string {
	for k := range d.All() {
		return k
	}
	raise("%s is an empty mapping", what)
	return ""
}

// dict makes a dict of keys and values in turn.
func dict(pairs ...any) *graph.Dict {
	d := &graph.Dict{}
	for pair := range slices.Chunk(pairs, 2) {
		v, _ := pair[1].(graph.Value) // nil is None
		d.Set(pair[0].(string), v)
	}
	return d
}

// childDict is d.setdefault(key, {}), whose result must be a dict.
func childDict(d *graph.Dict, key, what string) *graph.Dict {
	if v, ok := d.Lookup(key); ok {
		return dictOf(v, what)
	}
	child := &graph.Dict{}
	d.Set(key, child)
	return child
}

func beforeCopy(name string) string {
	base, _, _ := strings.Cut(name, "~")
	return base
}

func typeOf(address string) string {
	t, _, _ := strings.Cut(address, ".")
	return t
}

// pyLower is str.lower. The two languages differ in the one character whose
// lower case is two.
func pyLower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
}

// pyIsDigit is str.isdigit: decimal digits, and the characters with the Unicode
// property Numeric_Type=Digit, such as superscripts.
func pyIsDigit(s string) bool {
	other := [][2]rune{
		{0xb2, 0xb3},
		{0xb9, 0xb9},
		{0x1369, 0x1371},
		{0x19da, 0x19da},
		{0x2070, 0x2070},
		{0x2074, 0x2079},
		{0x2080, 0x2089},
		{0x2460, 0x2468},
		{0x2474, 0x247c},
		{0x2488, 0x2490},
		{0x24ea, 0x24ea},
		{0x24f5, 0x24fd},
		{0x24ff, 0x24ff},
		{0x2776, 0x277e},
		{0x2780, 0x2788},
		{0x278a, 0x2792},
		{0x10a40, 0x10a43},
		{0x10e60, 0x10e68},
		{0x11052, 0x1105a},
		{0x1f100, 0x1f10a},
	}
	for _, r := range s {
		ok := unicode.Is(unicode.Nd, r)
		for _, o := range other {
			ok = ok || r >= o[0] && r <= o[1]
		}
		if !ok {
			return false
		}
	}
	return s != ""
}

// osErrorText is str() of the OSError Python raises where Go returned err.
func osErrorText(err error, path string) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			return fmt.Sprintf("%v: %s", pathErr.Err, graph.PyRepr(graph.Str(path)))
		}
		return err.Error()
	}
	if errors.Is(errno, fs.ErrNotExist) { // Windows words and numbers it differently
		return "[Errno 2] No such file or directory: " + graph.PyRepr(graph.Str(path))
	}
	text := errno.Error()
	first, size := utf8.DecodeRuneInString(text)
	return fmt.Sprintf("[Errno %d] %c%s: %s", int(errno), unicode.ToUpper(first), text[size:], graph.PyRepr(graph.Str(path)))
}
