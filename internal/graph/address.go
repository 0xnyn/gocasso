package graph

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Mode tells managed resources from data sources.
type Mode uint8

const (
	// Managed is a resource block.
	Managed Mode = iota
	// Data is a data block, written with a "data." prefix.
	Data
)

// KeyKind says what an [InstanceKey] holds.
type KeyKind uint8

const (
	// NoKey means there is no index.
	NoKey KeyKind = iota
	// IntKey is a count index: [0].
	IntKey
	// StringKey is a for_each key: ["a"].
	StringKey
	// BareKey is an unquoted index that is not a number: [a]. Terraform does
	// not write these; the reference's older graphs do.
	BareKey
)

// InstanceKey is the index of a module or resource instance. The zero value
// means no index.
type InstanceKey struct {
	Kind KeyKind
	Int  int    // for IntKey
	Str  string // for StringKey (unescaped) and BareKey

	// raw is the text between the brackets when it is not the canonical form.
	raw string
}

// ModuleStep is one "module.<name>[<key>]" of a module path.
type ModuleStep struct {
	Name string
	Key  InstanceKey
}

// Address is a parsed node name:
//
//	module.<name>[<key>]. ... data.<type>.<name>[<key>]~<copy>
//
// where everything but type and name is optional. String returns exactly what
// was parsed.
type Address struct {
	Module []ModuleStep
	Mode   Mode
	Type   string
	Name   string
	Key    InstanceKey
	// Echo is a second index, found only in graphs written by older versions of
	// the reference, which doubled for_each keys: this["a"][a].
	Echo InstanceKey
	// Copy is N of a "~N" suffix, which marks numbered copies of one resource
	// in a diagram. 0 means there is none.
	Copy int
}

// AddressError reports a name that is not an address.
type AddressError struct {
	Input  string
	Offset int // in bytes
	Reason string
}

func (e *AddressError) Error() string {
	return fmt.Sprintf("bad address %q: %s at offset %d", e.Input, e.Reason, e.Offset)
}

// ParseAddress parses a node name. Anything it accepts, String reproduces.
func ParseAddress(s string) (Address, error) {
	p := addressParser{in: s}
	a, reason := p.parse()
	if reason != "" {
		return Address{}, &AddressError{Input: s, Offset: p.pos, Reason: reason}
	}
	return a, nil
}

// String returns the address as text.
func (a Address) String() string {
	var b strings.Builder
	if len(a.Module) > 0 {
		b.WriteString(a.ModulePath())
		b.WriteByte('.')
	}
	if a.Mode == Data {
		b.WriteString("data.")
	}
	b.WriteString(a.Type)
	b.WriteByte('.')
	b.WriteString(a.Name)
	b.WriteString(a.Key.String())
	b.WriteString(a.Echo.String())
	if a.Copy > 0 {
		b.WriteByte('~')
		b.WriteString(strconv.Itoa(a.Copy))
	}
	return b.String()
}

// ModulePath returns the module instance the node sits in, or "".
func (a Address) ModulePath() string {
	var b strings.Builder
	for i, m := range a.Module {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString("module.")
		b.WriteString(m.Name)
		b.WriteString(m.Key.String())
	}
	return b.String()
}

// Resource returns the address of the resource block: the same address without
// its own index and copy number. Module keys stay.
func (a Address) Resource() Address {
	a.Key, a.Echo, a.Copy = InstanceKey{}, InstanceKey{}, 0
	return a
}

// IsPseudo reports whether the type is one of the reference's own tv_ types,
// which are not Terraform resource types.
func (a Address) IsPseudo() bool { return strings.HasPrefix(a.Type, "tv_") }

// String returns the index with its brackets, or "" if there is none.
func (k InstanceKey) String() string {
	switch {
	case k.Kind == NoKey:
		return ""
	case k.raw != "":
		return "[" + k.raw + "]"
	case k.Kind == IntKey:
		return "[" + strconv.Itoa(k.Int) + "]"
	case k.Kind == StringKey:
		return "[" + quoteKey(k.Str) + "]"
	default:
		return "[" + k.Str + "]"
	}
}

type addressParser struct {
	in  string
	pos int
}

func (p *addressParser) rest() string { return p.in[p.pos:] }

func (p *addressParser) accept(s string) bool {
	if !strings.HasPrefix(p.rest(), s) {
		return false
	}
	p.pos += len(s)
	return true
}

// parse returns the address, or the reason why there is none; p.pos then says
// where.
func (p *addressParser) parse() (Address, string) {
	var a Address
	for p.accept("module.") {
		var step ModuleStep
		if step.Name = p.identifier(); step.Name == "" {
			return a, "expected a module name"
		}
		var reason string
		if step.Key, reason = p.key(); reason != "" {
			return a, reason
		}
		if !p.accept(".") {
			return a, `expected "." after the module`
		}
		a.Module = append(a.Module, step)
	}
	if p.accept("data.") {
		a.Mode = Data
	}
	if a.Type = p.identifier(); a.Type == "" {
		return a, "expected a resource type"
	}
	if !p.accept(".") {
		return a, `expected "." after the type`
	}
	if a.Name = p.identifier(); a.Name == "" {
		return a, "expected a resource name"
	}
	var reason string
	if a.Key, reason = p.key(); reason != "" {
		return a, reason
	}
	if a.Echo, reason = p.key(); reason != "" {
		return a, reason
	}
	if p.accept("~") {
		digits := p.digits()
		n, err := strconv.Atoi(digits)
		if err != nil || n == 0 || digits[0] == '0' {
			return a, "expected a copy number"
		}
		a.Copy = n
		p.pos += len(digits)
	}
	if p.pos < len(p.in) {
		return a, "unexpected text"
	}
	return a, ""
}

// identifier reads letters, digits, "_" and "-". Terraform wants a letter or
// "_" first; numbers are let through because the reference invents such names.
func (p *addressParser) identifier() string {
	rest := p.rest()
	end := strings.IndexFunc(rest, func(r rune) bool {
		return r == utf8.RuneError || (r != '_' && r != '-' && !unicode.IsLetter(r) &&
			!unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Mc, r))
	})
	if end < 0 {
		end = len(rest)
	}
	p.pos += end
	return rest[:end]
}

func (p *addressParser) digits() string {
	rest := p.rest()
	return rest[:len(rest)-len(strings.TrimLeft(rest, "0123456789"))]
}

func (p *addressParser) key() (InstanceKey, string) {
	if !p.accept("[") {
		return InstanceKey{}, ""
	}
	if strings.HasPrefix(p.rest(), `"`) {
		return p.quotedKey()
	}
	end := strings.IndexAny(p.rest(), `[]"`)
	if end <= 0 || p.rest()[end] != ']' {
		return InstanceKey{}, "expected an index and a closing bracket"
	}
	text := p.rest()[:end]
	p.pos += end + 1
	if n, err := strconv.Atoi(text); err == nil && strconv.Itoa(n) == text {
		return InstanceKey{Kind: IntKey, Int: n}, ""
	}
	return InstanceKey{Kind: BareKey, Str: text}, ""
}

func (p *addressParser) quotedKey() (InstanceKey, string) {
	rest := p.rest()
	end := 1
	for end < len(rest) && rest[end] != '"' {
		if rest[end] == '\\' {
			end++
		}
		end++
	}
	if end >= len(rest) {
		return InstanceKey{}, "unterminated string"
	}
	quoted := rest[:end+1]
	value, ok := unquoteKey(quoted[1:end])
	if !ok {
		return InstanceKey{}, "bad escape in string"
	}
	p.pos += len(quoted)
	if !p.accept("]") {
		return InstanceKey{}, "expected a closing bracket"
	}
	k := InstanceKey{Kind: StringKey, Str: value}
	if quoteKey(value) != quoted {
		k.raw = quoted
	}
	return k, ""
}

// quoteKey writes a string key the way Terraform does in addresses.
func quoteKey(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case (r == '$' || r == '%') && strings.HasPrefix(s[i+1:], "{"):
			b.WriteRune(r)
			b.WriteRune(r)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func unquoteKey(s string) (string, bool) {
	if !utf8.ValidString(s) {
		return "", false
	}
	var b strings.Builder
	for len(s) > 0 {
		switch {
		case strings.HasPrefix(s, "$${"), strings.HasPrefix(s, "%%{"):
			b.WriteString(s[1:3])
			s = s[3:]
			continue
		case s[0] != '\\':
			b.WriteByte(s[0])
			s = s[1:]
			continue
		}
		// A backslash is never last: the parser took the next byte with it.
		size := 2
		switch s[1] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '"', '\\':
			b.WriteByte(s[1])
		case 'u', 'U':
			size = 6
			if s[1] == 'U' {
				size = 10
			}
			if len(s) < size {
				return "", false
			}
			n, err := strconv.ParseUint(s[2:size], 16, 32)
			if err != nil || n > unicode.MaxRune || !utf8.ValidRune(rune(n)) {
				return "", false
			}
			b.WriteRune(rune(n))
		default:
			return "", false
		}
		s = s[size:]
	}
	return b.String(), true
}
