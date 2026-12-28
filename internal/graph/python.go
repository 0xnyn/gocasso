package graph

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Character classes of Python's re module for str patterns. RE2's \w, \d and \s
// are ASCII only, Python's are not.
const (
	pyWord  = `[\p{L}\p{N}_]`
	pyDigit = `\p{Nd}`
	pySpace = `[\t-\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
	// pyEnd is Python's $, which also matches before a final newline. The
	// newline lands in the last capture group, to be put back.
	pyEnd = `(\n?)\z`
)

// PyStr is Python's str(v): a string is itself, anything else its [PyRepr].
//
// The reference turns metadata into text and searches it, so the exact form
// decides which resources get linked.
func PyStr(v Value) string {
	if s, ok := v.(Str); ok {
		return string(s)
	}
	return PyRepr(v)
}

// PyRepr is Python's repr(v). For a set, whose order Python leaves open, items
// appear in insertion order; a frozenset is written like a set.
func PyRepr(v Value) string {
	var b strings.Builder
	writeRepr(&b, v)
	return b.String()
}

func writeRepr(b *strings.Builder, v Value) {
	switch v := v.(type) {
	case nil:
		b.WriteString("None")
	case Bool:
		if v {
			b.WriteString("True")
		} else {
			b.WriteString("False")
		}
	case Int:
		b.WriteString(strconv.FormatInt(int64(v), 10))
	case *BigInt:
		b.WriteString(v.String())
	case Float:
		b.WriteString(floatRepr(float64(v), "inf", "nan"))
	case Str:
		writeStrRepr(b, string(v))
	case *List:
		writeReprItems(b, "[", v.Items, "]")
	case *Dict:
		b.WriteByte('{')
		first := true
		for k, x := range v.All() {
			if !first {
				b.WriteString(", ")
			}
			first = false
			writeStrRepr(b, k)
			b.WriteString(": ")
			writeRepr(b, x)
		}
		b.WriteByte('}')
	case *Set:
		if len(v.items) == 0 {
			b.WriteString("set()")
			return
		}
		writeReprItems(b, "{", v.items, "}")
	}
}

func writeReprItems(b *strings.Builder, open string, items []Value, end string) {
	b.WriteString(open)
	for i, x := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		writeRepr(b, x)
	}
	b.WriteString(end)
}

// writeStrRepr quotes s with single quotes, or with double quotes if s has
// single quotes and no double ones.
func writeStrRepr(b *strings.Builder, s string) {
	quote := '\''
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	const hex = "0123456789abcdef"
	escape := func(kind byte, r rune, digits int) {
		b.WriteByte('\\')
		b.WriteByte(kind)
		for i := digits - 1; i >= 0; i-- {
			b.WriteByte(hex[r>>(4*i)&0xf])
		}
	}
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case pyPrintable(r):
			b.WriteRune(r)
		case r <= 0xff:
			escape('x', r, 2)
		case r <= 0xffff:
			escape('u', r, 4)
		default:
			escape('U', r, 8)
		}
	}
	b.WriteRune(quote)
}

// pyPrintable is str.isprintable for one character. Both languages define it by
// Unicode category, so they differ only where their Unicode versions do.
func pyPrintable(r rune) bool { return unicode.IsPrint(r) && !unicode.Is(unicode17, r) }

// floatRepr is float.__repr__: the shortest digits that read back the same,
// with an exponent below 1e-4 and from 1e16.
func floatRepr(f float64, inf, nan string) string {
	switch {
	case math.IsNaN(f):
		return nan
	case math.IsInf(f, 1):
		return inf
	case math.IsInf(f, -1):
		return "-" + inf
	}
	exp := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±xx, two digits or more
	_, e, _ := strings.Cut(exp, "e")
	if n, err := strconv.Atoi(e); err == nil && (n < -4 || n >= 16) {
		return exp
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// pySpaceRune is str.isspace for one character: Go's definition plus the four
// ASCII separators.
func pySpaceRune(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// PyStrip is str.strip() without arguments.
func PyStrip(s string) string { return strings.TrimFunc(s, pySpaceRune) }
