package interp

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// PythonError stands for an exception the reference does not catch here; its
// error boundary then reports it as a TerraVision bug.
type PythonError struct {
	Type    string // "KeyError"
	Message string // str() of the exception, more or less
}

func (e *PythonError) Error() string { return e.Type + ": " + e.Message }

// ExitError is returned where the reference prints a message and ends the
// program with status 1.
type ExitError struct{ Message string }

func (e *ExitError) Error() string { return e.Message }

func keyError(key string) error {
	return &PythonError{Type: "KeyError", Message: graph.PyRepr(graph.Str(key))}
}

func typeError(format string, args ...any) error {
	return &PythonError{Type: "TypeError", Message: fmt.Sprintf(format, args...)}
}

func indexError(what string) error {
	return &PythonError{Type: "IndexError", Message: what + " index out of range"}
}

func typeName(v graph.Value) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case graph.Bool:
		return "bool"
	case graph.Int, *graph.BigInt:
		return "int"
	case graph.Float:
		return "float"
	case graph.Str:
		return "str"
	case *graph.List:
		return "list"
	case *graph.Dict:
		return "dict"
	case *graph.Set:
		return "set"
	}
	return "object"
}

// required returns a field of the state, or the KeyError of tfdata[key].
func required(d *graph.Dict, key string) (*graph.Dict, error) {
	if d == nil {
		return nil, keyError(key)
	}
	return d, nil
}

// asDict returns v for a call of a dict method on it.
func asDict(v graph.Value) (*graph.Dict, error) {
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, &PythonError{
			Type:    "AttributeError",
			Message: fmt.Sprintf("'%s' object is not a dict", typeName(v)),
		}
	}
	return d, nil
}

// orEmpty is "v or {}", for a value that a dict method is called on.
func orEmpty(v graph.Value) (*graph.Dict, error) {
	if !graph.Truthy(v) {
		return &graph.Dict{}, nil
	}
	return asDict(v)
}

// getItem is v[key].
func getItem(v graph.Value, key string) (graph.Value, error) {
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, typeError("'%s' object cannot be indexed with a str", typeName(v))
	}
	item, ok := d.Lookup(key)
	if !ok {
		return nil, keyError(key)
	}
	return item, nil
}

// getPath is v[k1][k2]...
func getPath(v graph.Value, keys ...string) (graph.Value, error) {
	for _, key := range keys {
		var err error
		if v, err = getItem(v, key); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// firstItem is v[0].
func firstItem(v graph.Value) (graph.Value, error) {
	switch v := v.(type) {
	case graph.Str:
		for _, r := range string(v) {
			return graph.Str(string(r)), nil
		}
		return nil, indexError("string")
	case *graph.List:
		if len(v.Items) == 0 {
			return nil, indexError("list")
		}
		return v.Items[0], nil
	case *graph.Dict:
		return nil, &PythonError{Type: "KeyError", Message: "0"}
	default:
		return nil, typeError("'%s' object is not subscriptable", typeName(v))
	}
}

// contains is "s in v".
func contains(v graph.Value, s string) (bool, error) {
	switch v := v.(type) {
	case graph.Str:
		return strings.Contains(string(v), s), nil
	case *graph.List:
		return v.Contains(graph.Str(s)), nil
	case *graph.Dict:
		return v.Has(s), nil
	case *graph.Set:
		return v.Has(graph.Str(s)), nil
	default:
		return false, typeError("argument of type '%s' is not iterable", typeName(v))
	}
}

// items is list(v): what a for loop over v sees.
func items(v graph.Value) ([]graph.Value, error) {
	switch v := v.(type) {
	case graph.Str:
		var chars []graph.Value
		for _, r := range string(v) {
			chars = append(chars, graph.Str(string(r)))
		}
		return chars, nil
	case *graph.List:
		return v.Items, nil
	case *graph.Dict:
		return graph.NewStrList(v.Keys()...).Items, nil
	case *graph.Set:
		return v.Items(), nil
	default:
		return nil, typeError("'%s' object is not iterable", typeName(v))
	}
}

// lower is str.lower. Unlike strings.ToLower it has the two rules for which one
// character is not enough: a dotted capital I, and a sigma at a word's end.
func lower(s string) string {
	if !strings.ContainsAny(s, "İΣ") {
		return strings.ToLower(s)
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch r {
		case 'İ':
			b.WriteString("i\u0307")
		case 'Σ':
			if casedNext(runes, i, -1) && !casedNext(runes, i, 1) {
				b.WriteRune('ς')
			} else {
				b.WriteRune('σ')
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// casedNext reports whether the next character in a direction is a cased
// letter, looking past those that Unicode calls case-ignorable.
func casedNext(runes []rune, i, step int) bool {
	for i += step; i >= 0 && i < len(runes); i += step {
		r := runes[i]
		if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) ||
			strings.ContainsRune("'.:·’‘․", r) {
			continue
		}
		return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt)
	}
	return false
}

var integer = regexp.MustCompile(`^[+-]?[0-9]+(_[0-9]+)*$`)

// parseInt is str(int(s)), for ASCII digits.
func parseInt(s string) (string, error) {
	digits := graph.PyStrip(s)
	n, ok := new(big.Int).SetString(strings.ReplaceAll(digits, "_", ""), 10)
	if !ok || !integer.MatchString(digits) {
		return "", &PythonError{
			Type:    "ValueError",
			Message: "invalid literal for int() with base 10: " + graph.PyRepr(graph.Str(s)),
		}
	}
	return n.String(), nil
}

// parentDir is str(PurePosixPath(p).parent), which, unlike
// graph.NormPath, keeps "..".
func parentDir(p string) string {
	root := rootOf(p)
	var parts []string
	for part := range strings.SplitSeq(p, "/") {
		if part != "" && part != "." {
			parts = append(parts, part)
		}
	}
	if len(parts) > 0 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 && root == "" {
		return "."
	}
	return root + strings.Join(parts, "/")
}

// rootOf returns the leading slash, or both if there are exactly two, which
// POSIX leaves to the system to interpret.
func rootOf(p string) string {
	switch {
	case strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///"):
		return "//"
	case strings.HasPrefix(p, "/"):
		return "/"
	}
	return ""
}

// baseName is os.path.basename, dirName os.path.dirname.
func baseName(p string) string { return p[strings.LastIndex(p, "/")+1:] }

func dirName(p string) string {
	head := p[:strings.LastIndex(p, "/")+1]
	if trimmed := strings.TrimRight(head, "/"); trimmed != "" {
		return trimmed
	}
	return head
}

// firstChars is s[:n].
func firstChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
