package expand

import (
	"math"
	"math/big"
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Python's \w and \s, which unlike RE2's are not limited to ASCII.
const (
	pyWord  = `[\p{L}\p{N}_]`
	pySpace = `[\t-\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
)

// compilePython compiles a pattern of the rule tables with the meaning it has
// in Python: \w and \s cover Unicode, and a final $ also matches before a
// newline at the end. It does not handle \w or \s inside a character class,
// which no table uses.
func compilePython(pattern string) (*regexp.Regexp, error) {
	if p, ok := strings.CutSuffix(pattern, "$"); ok && !strings.HasSuffix(p, `\`) {
		pattern = p + `\n?\z`
	}
	return regexp.Compile(strings.NewReplacer(`\w`, pyWord, `\s`, pySpace).Replace(pattern))
}

// parseCount is _parse_count_value: a count as a whole number, 1 if it is a
// text without one or no number at all.
//
// Upstream quirk (KW-107): Bool(true), the marker for "known after apply", counts as 1,
// and an expression that was not resolved too.
func parseCount(v graph.Value) (*big.Int, error) {
	switch v := v.(type) {
	case graph.Bool:
		if !v {
			return new(big.Int), nil
		}
	case graph.Int:
		return big.NewInt(int64(v)), nil
	case *graph.BigInt:
		return new(big.Int).Set(&v.Int), nil
	case graph.Float:
		f := float64(v)
		if math.IsNaN(f) {
			return nil, &CrashError{Exception: "ValueError", Detail: "cannot convert float NaN to integer"}
		}
		if math.IsInf(f, 0) {
			return nil, &CrashError{Exception: "OverflowError", Detail: "cannot convert float infinity to integer"}
		}
		n, _ := big.NewFloat(f).Int(nil)
		return n, nil
	case graph.Str:
		if n, ok := graph.PyInt(strings.ReplaceAll(string(v), `"`, "")); ok {
			return n, nil
		}
	}
	return big.NewInt(1), nil
}

// isInt is isinstance(v, int), which True and False pass.
func isInt(v graph.Value) bool {
	switch v.(type) {
	case graph.Bool, graph.Int, *graph.BigInt:
		return true
	default:
		return false
	}
}

// firstType is the idiom name.split(".")[0]. For a resource in a module that is
// "module", not its type.
func firstType(name string) string {
	kind, _, _ := strings.Cut(name, ".")
	return kind
}

// isCopy is the idiom "~" in name. Upstream quirk (KW-112): a for_each key with a "~"
// makes a resource look like a numbered copy too.
func isCopy(name string) bool { return strings.Contains(name, "~") }

// original is the idiom name.split("~")[0].
func original(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// copySuffix is the idiom name.split("~")[1], for a name that has a "~".
func copySuffix(name string) string { return strings.Split(name, "~")[1] }
