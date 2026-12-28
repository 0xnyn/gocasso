package pyhcl2

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// symbol is a terminal or a rule of the grammar.
type symbol uint8

func (s symbol) String() string { return symbolNames[s] }

// token is a piece of the text.
type token struct {
	kind symbol
	text string
	pos  int // byte offset in the text
}

// scanner recognises the terminals that are acceptable in some parser state.
type scanner struct {
	terminals []symbol
	keywords  []symbol
}

// next returns the token at pos, skipping blanks. ok is false if nothing
// acceptable is there; the end of the text is a token of kind tEnd.
//
// The first terminal that matches wins, not the longest.
func (s *scanner) next(text string, pos int) (t token, ok bool) {
	for pos < len(text) {
		kind, n := s.match(text[pos:])
		if n == 0 {
			return token{pos: pos}, false
		}
		if kind != tIgnore0 {
			return token{kind: kind, text: text[pos : pos+n], pos: pos}, true
		}
		pos += n
	}
	return token{kind: tEnd, pos: pos}, true
}

func (s *scanner) match(text string) (symbol, int) {
	for _, kind := range s.terminals {
		n := matchTerminal(kind, text)
		if n == 0 {
			continue
		}
		if kind == tName {
			for _, keyword := range s.keywords {
				if text[:n] == literals[keyword] {
					return keyword, n
				}
			}
		}
		return kind, n
	}
	return 0, 0
}

// matchTerminal returns the length of the terminal at the start of text, 0 if
// it is not there. Each case is the terminal's regular expression by hand,
// because they need lookahead and back references.
func matchTerminal(kind symbol, text string) int {
	switch kind { //nolint:exhaustive // all others are in literals
	case tIgnore0:
		return span(text, " \t\r")
	case tNlOrComment:
		return matchNewlineOrComment(text)
	case tName:
		if !isLetter(text[0]) && text[0] != '_' {
			return 0
		}
		return spanFunc(text, func(c byte) bool { return isLetter(c) || isDigit(c) || c == '_' || c == '-' })
	case tEq:
		n := span(text, " \t")
		if !strings.HasPrefix(text[n:], "=") || hasAnyPrefix(text[n+1:], "=", ">") {
			return 0
		}
		return n + 1
	case tColon:
		n := span(text, " \t")
		if !strings.HasPrefix(text[n:], ":") || strings.HasPrefix(text[n+1:], ":") {
			return 0
		}
		return n + 1
	case tIntLiteral:
		return matchInt(text)
	case tFloatLiteral:
		return matchFloat(text)
	case tStringChars:
		return matchStringChars(text)
	case tEscapedInterpolation:
		return matchEscapedBraces(text, "$${")
	case tEscapedDirective:
		return matchEscapedBraces(text, "%%{")
	case tTemplateString:
		return matchTemplateString(text)
	case tHeredocTemplate:
		return matchHeredoc(text, "<<")
	case tHeredocTemplateTrim:
		return matchHeredoc(text, "<<-")
	default:
		if literal := literals[kind]; literal != "" && strings.HasPrefix(text, literal) {
			return len(literal)
		}
		return 0
	}
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
func isDigit(c byte) bool  { return '0' <= c && c <= '9' }

// span returns how many bytes at the start of text are in set.
func span(text, set string) int {
	return spanFunc(text, func(c byte) bool { return strings.IndexByte(set, c) >= 0 })
}

func spanFunc(text string, f func(byte) bool) int {
	n := 0
	for n < len(text) && f(text[n]) {
		n++
	}
	return n
}

func hasAnyPrefix(text string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(text, p) })
}

// matchNewlineOrComment is /\*(.|\n)*?\*/, //.*\n, #.*\n or \n[ \t]*.
func matchNewlineOrComment(text string) int {
	switch {
	case strings.HasPrefix(text, "/*"):
		if end := strings.Index(text[2:], "*/"); end >= 0 {
			return end + 4
		}
		return 0
	case hasAnyPrefix(text, "//", "#"):
		return strings.IndexByte(text, '\n') + 1
	case text[0] == '\n':
		return 1 + span(text[1:], " \t")
	default:
		return 0
	}
}

// matchInt is (-[0-9])?[0-9]+. So "-5" is not one, but "-55" is.
func matchInt(text string) int {
	n := 0
	if text[0] == '-' {
		n = 2
		if len(text) < 2 || !isDigit(text[1]) {
			return 0
		}
	}
	digits := spanFunc(text[min(n, len(text)):], isDigit)
	if digits == 0 {
		return 0
	}
	return n + digits
}

// matchFloat is (I|S)\.[0-9]+E?|(I|S)E, where I is matchInt's expression, S is
// (-[0-9])+ and E is [eE][+-]?[0-9]+.
func matchFloat(text string) int {
	signed := 0
	for strings.HasPrefix(text[signed:], "-") && signed+1 < len(text) && isDigit(text[signed+1]) {
		signed += 2
	}
	starts := []int{signed, matchInt(text)}
	for _, n := range starts {
		if n == 0 || !strings.HasPrefix(text[n:], ".") {
			continue
		}
		if digits := spanFunc(text[n+1:], isDigit); digits > 0 {
			n += 1 + digits
			return n + matchExponent(text[n:])
		}
	}
	for _, n := range starts {
		if e := matchExponent(text[n:]); n > 0 && e > 0 {
			return n + e
		}
	}
	return 0
}

func matchExponent(text string) int {
	if !hasAnyPrefix(text, "e", "E") {
		return 0
	}
	n := 1
	if hasAnyPrefix(text[1:], "+", "-") {
		n = 2
	}
	digits := spanFunc(text[n:], isDigit)
	if digits == 0 {
		return 0
	}
	return n + digits
}

// matchStringChars matches literal text in a string up to a quote or a
// template. Unlike in HCL it may contain newlines, though not after a
// backslash.
func matchStringChars(text string) int {
	n := 0
	for n < len(text) {
		rest := text[n:]
		switch {
		case rest[0] == '"' || hasAnyPrefix(rest, "${", "$${", "%{", "%%{"):
			return n
		case rest[0] == '\\':
			_, size := utf8.DecodeRuneInString(rest[1:])
			if size == 0 || rest[1] == '\n' {
				return n
			}
			n += 1 + size
		default:
			n++
		}
	}
	return n
}

// matchEscapedBraces is the opening and then [^}]*}.
func matchEscapedBraces(text, open string) int {
	if !strings.HasPrefix(text, open) {
		return 0
	}
	return strings.IndexByte(text, '}') + 1
}

// matchTemplateString matches \"...\", a string inside a directive of a string.
// In it a backslash must come in twos and takes one more character along.
func matchTemplateString(text string) int {
	const quote = `\"`
	if !strings.HasPrefix(text, quote) {
		return 0
	}
	for n := len(quote); n < len(text); {
		rest := text[n:]
		switch {
		case strings.HasPrefix(rest, quote):
			return n + len(quote)
		case strings.HasPrefix(rest, `\\`):
			_, size := utf8.DecodeRuneInString(rest[2:])
			if size == 0 || rest[2] == '\n' {
				return 0
			}
			n += 2 + size
		case rest[0] == '"' || rest[0] == '\\':
			return 0
		default:
			n++
		}
	}
	return 0
}

// heredocMarker returns the marker of a heredoc and where the line after it
// starts, or 0.
func heredocMarker(text, open string) (marker string, body int) {
	if !strings.HasPrefix(text, open) {
		return "", 0
	}
	rest := text[len(open):]
	if rest == "" || !isLetter(rest[0]) {
		return "", 0
	}
	n := spanFunc(rest, func(c byte) bool {
		return isLetter(c) || isDigit(c) || c == '.' || c == '_' || c == '-'
	})
	end := matchLineEnd(rest[n:])
	if end == 0 {
		return "", 0
	}
	return rest[:n], len(open) + n + end
}

// matchHeredoc matches up to the first line that has nothing but the marker,
// including its newline. White space in front of the marker may span lines.
func matchHeredoc(text, open string) int {
	marker, start := heredocMarker(text, open)
	if start == 0 {
		return 0
	}
	for n := start; ; {
		rest := strings.TrimLeftFunc(text[n:], isPySpace)
		if after, ok := strings.CutPrefix(rest, marker); ok {
			if end := matchLineEnd(after); end > 0 {
				return len(text) - len(after) + end
			}
		}
		newline := strings.IndexByte(text[n:], '\n')
		if newline < 0 {
			return 0
		}
		n += newline + 1
	}
}

// matchLineEnd is \r?\n.
func matchLineEnd(text string) int {
	switch {
	case strings.HasPrefix(text, "\n"):
		return 1
	case strings.HasPrefix(text, "\r\n"):
		return 2
	default:
		return 0
	}
}

// isPySpace is \s in a regular expression and str.isspace.
func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || 0x1c <= r && r <= 0x1f
}
