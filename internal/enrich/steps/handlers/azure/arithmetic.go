package azurehandlers

import (
	"math"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// evalZoneArithmetic is _eval_zone_arithmetic: it computes a Python expression of
// whole numbers, + - * / // and parentheses, of at most 100 characters. For
// anything else, and for a division by zero, it returns false: the caller treats
// ValueError, SyntaxError and ZeroDivisionError alike, and with that length no
// other exception is possible.
//
// The result is Python's: "/" gives a float, "//" rounds down.
func evalZoneArithmetic(expression string) (graph.Value, bool) {
	if utf8.RuneCountInString(expression) > 100 {
		return nil, false
	}
	p := &arithmetic{in: strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(expression)}
	if !p.startLine() {
		return nil, false
	}
	n := p.sum()
	p.space()
	if p.peek() == '\n' {
		p.pos++
		if !p.startLine() { // even if only the end follows
			return nil, false
		}
	}
	if p.failed || p.pos != len(p.in) {
		return nil, false
	}
	return n.value(), true
}

// arithmetic is a recursive-descent parser that computes as it reads. After a
// failure the results mean nothing.
type arithmetic struct {
	in     string
	pos    int
	depth  int // open parentheses, inside which line breaks are white space
	failed bool
}

func (p *arithmetic) peek() byte {
	if p.pos < len(p.in) {
		return p.in[p.pos]
	}
	return 0
}

// startLine skips empty and comment lines. It returns false if what follows is
// indented, which an expression must not be.
func (p *arithmetic) startLine() bool {
	for indented := false; ; {
		switch c := p.peek(); {
		case c == ' ' || c == '\t':
			indented = true
			p.pos++
		case c == '\f':
			indented = false
			p.pos++
		case p.joinsLine():
			p.pos += 2
		case c == '\n':
			indented = false
			p.pos++
		case c == '#':
			indented = false
			p.comment()
		default:
			return !indented
		}
	}
}

// joinsLine reports whether there is a backslash at the end of a line that is
// not the last.
func (p *arithmetic) joinsLine() bool {
	return strings.HasPrefix(p.in[p.pos:], "\\\n") && p.pos+2 < len(p.in)
}

func (p *arithmetic) comment() {
	if end := strings.IndexByte(p.in[p.pos:], '\n'); end >= 0 {
		p.pos += end
	} else {
		p.pos = len(p.in)
	}
}

// space skips white space, comments and joined lines.
func (p *arithmetic) space() {
	for {
		switch c := p.peek(); {
		case c == ' ' || c == '\t' || c == '\f' || c == '\n' && p.depth > 0:
			p.pos++
		case p.joinsLine():
			p.pos += 2
		case c == '#':
			p.comment()
		default:
			return
		}
	}
}

// operator reads one of the given operators, or "".
func (p *arithmetic) operator(operators ...string) string {
	p.space()
	for _, op := range operators {
		if strings.HasPrefix(p.in[p.pos:], op) {
			p.pos += len(op)
			return op
		}
	}
	return ""
}

func (p *arithmetic) sum() number {
	n := p.product()
	for !p.failed {
		op := p.operator("+", "-")
		if op == "" {
			break
		}
		n = p.compute(op, n, p.product())
	}
	return n
}

func (p *arithmetic) product() number {
	n := p.factor()
	for !p.failed {
		op := p.operator("//", "/", "*")
		if op == "" {
			break
		}
		n = p.compute(op, n, p.factor())
	}
	return n
}

// wholeNumber is an integer literal. A decimal one other than zero must not
// start with a zero.
var wholeNumber = regexp.MustCompile(`\A(?:0[xX](?:_?[0-9a-fA-F])+|0[oO](?:_?[0-7])+|0[bB](?:_?[01])+|[1-9](?:_?[0-9])*|0(?:_?0)*)`)

func (p *arithmetic) factor() number {
	switch p.operator("+", "-", "(") {
	case "+":
		return p.factor()
	case "-":
		return p.factor().negated()
	case "(":
		p.depth++
		n := p.sum()
		if p.operator(")") == "" {
			p.failed = true
		}
		p.depth--
		return n
	}
	literal := wholeNumber.FindString(p.in[p.pos:])
	p.pos += len(literal)
	n, ok := new(big.Int).SetString(literal, 0)
	if !ok {
		p.failed = true
		return number{}
	}
	return number{whole: n}
}

// number is an int, or a float if whole is nil.
type number struct {
	whole *big.Int
	float float64
}

func (n number) value() graph.Value {
	switch {
	case n.whole == nil:
		return graph.Float(n.float)
	case n.whole.IsInt64():
		return graph.Int(n.whole.Int64())
	default:
		b := &graph.BigInt{}
		b.Set(n.whole)
		return b
	}
}

func (n number) asFloat() float64 {
	if n.whole == nil {
		return n.float
	}
	f, _ := new(big.Float).SetInt(n.whole).Float64()
	return f
}

func (n number) negated() number {
	if n.whole == nil {
		return number{float: -n.float}
	}
	return number{whole: new(big.Int).Neg(n.whole)}
}

func (p *arithmetic) compute(op string, a, b number) number {
	if p.failed || op[0] == '/' && b.asFloat() == 0 {
		p.failed = true
		return number{}
	}
	if a.whole != nil && b.whole != nil {
		n := &big.Int{}
		switch op {
		case "+":
			n.Add(a.whole, b.whole)
		case "-":
			n.Sub(a.whole, b.whole)
		case "*":
			n.Mul(a.whole, b.whole)
		case "//":
			rest := &big.Int{}
			n.QuoRem(a.whole, b.whole, rest)
			if rest.Sign()*b.whole.Sign() < 0 {
				n.Sub(n, big.NewInt(1))
			}
		default:
			if a.whole.Sign() == 0 && b.whole.Sign() < 0 {
				return number{float: math.Copysign(0, -1)}
			}
			// The exact quotient, rounded once
			f, _ := new(big.Rat).SetFrac(a.whole, b.whole).Float64()
			return number{float: f}
		}
		return number{whole: n}
	}
	x, y := a.asFloat(), b.asFloat()
	switch op {
	case "+":
		return number{float: x + y}
	case "-":
		return number{float: x - y}
	case "*":
		return number{float: x * y}
	case "//":
		return number{float: floorDivide(x, y)}
	default:
		return number{float: x / y}
	}
}

// floorDivide is x // y for floats, computed as CPython does it.
func floorDivide(x, y float64) float64 {
	rest := math.Mod(x, y)
	quotient := (x - rest) / y
	if rest != 0 && (y < 0) != (rest < 0) {
		quotient--
	}
	if quotient == 0 {
		return math.Copysign(0, x/y)
	}
	floor := math.Floor(quotient)
	if quotient-floor > 0.5 {
		floor++
	}
	return floor
}
