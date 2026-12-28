package dot

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SyntaxError is DOT that cannot be read.
type SyntaxError struct {
	Line   int
	Reason string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("DOT line %d: %s", e.Line, e.Reason) }

type kind uint8

const (
	eof     kind = iota
	atom         // a name, number, quoted or HTML string
	keyword      // text is in lower case
	punct        // text is one of { } [ ] ; , : = + -> --
)

type token struct {
	kind kind
	text string
	html bool
	line int
}

func (t token) String() string {
	if t.kind == eof {
		return "the end of the file"
	}
	return fmt.Sprintf("%q", t.text)
}

type lexer struct {
	src  string
	pos  int
	line int
}

func (l *lexer) errorf(format string, args ...any) error {
	return &SyntaxError{l.line, fmt.Sprintf(format, args...)}
}

// space skips white space and comments. Like a "//", a "#" starts a comment
// anywhere.
func (l *lexer) space() error {
	for l.pos < len(l.src) {
		rest := l.src[l.pos:]
		switch {
		case rest[0] == '\n':
			l.line++
			l.pos++
		case strings.IndexByte(" \t\r\f\v", rest[0]) >= 0:
			l.pos++
		case strings.HasPrefix(rest, "//"), rest[0] == '#':
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			l.pos += end
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				return l.errorf("comment without end")
			}
			l.line += strings.Count(rest[:end+4], "\n")
			l.pos += end + 4
		default:
			return nil
		}
	}
	return nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf
}

func (l *lexer) next() (token, error) {
	if err := l.space(); err != nil {
		return token{}, err
	}
	line := l.line
	if l.pos == len(l.src) {
		return token{line: line}, nil
	}
	rest := l.src[l.pos:]
	take := func(k kind, n int) token {
		l.pos += n
		return token{kind: k, text: rest[:n], line: line}
	}
	c := rest[0]
	switch {
	case c == '"':
		text, err := l.quoted()
		return token{kind: atom, text: text, line: line}, err
	case c == '<':
		text, err := l.html()
		return token{kind: atom, text: text, html: true, line: line}, err
	case isNameByte(c):
		n := 1
		for n < len(rest) && (isNameByte(rest[n]) || isDigit(rest[n])) {
			n++
		}
		switch word := strings.ToLower(rest[:n]); word {
		case "digraph", "graph", "subgraph", "node", "edge", "strict":
			l.pos += n
			return token{kind: keyword, text: word, line: line}, nil
		}
		return take(atom, n), nil
	case strings.HasPrefix(rest, "->"), strings.HasPrefix(rest, "--"):
		return take(punct, 2), nil
	case strings.IndexByte("{}[];,:=+", c) >= 0:
		return take(punct, 1), nil
	}
	if n := numberLen(rest); n > 0 {
		if n < len(rest) && (isNameByte(rest[n]) || rest[n] == '.' || isDigit(rest[n])) {
			return token{}, l.errorf("ambiguous number %q; quote it", rest[:n+1])
		}
		return take(atom, n), nil
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return token{}, l.errorf("unexpected character %q", r)
}

// numberLen is the length of -?([0-9]+(\.[0-9]*)?|\.[0-9]+) at the start of s.
func numberLen(s string) int {
	n := 0
	if s[0] == '-' {
		n = 1
	}
	digits := 0
	for n < len(s) && isDigit(s[n]) {
		n++
		digits++
	}
	if n < len(s) && s[n] == '.' {
		n++
		for n < len(s) && isDigit(s[n]) {
			n++
			digits++
		}
	}
	if digits == 0 {
		return 0
	}
	return n
}

// quoted reads a quoted string. As in Graphviz only \" and an escaped line end
// are resolved; every other backslash stays, for whoever reads the label.
func (l *lexer) quoted() (string, error) {
	var b strings.Builder
	for i := l.pos + 1; i < len(l.src); i++ {
		c := l.src[i]
		switch c {
		case '"':
			l.pos = i + 1
			return b.String(), nil
		case '\n':
			l.line++
		case '\\':
			if i+1 == len(l.src) {
				continue
			}
			i++
			switch next := l.src[i]; {
			case next == '"':
				b.WriteByte('"')
			case next == '\n':
				l.line++
			case next == '\r' && i+1 < len(l.src) && l.src[i+1] == '\n':
				l.line++
				i++
			case next == '\\':
				b.WriteString(`\\`)
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
			}
			continue
		}
		b.WriteByte(c)
	}
	return "", l.errorf("string without end")
}

// html reads <...>, with everything between the outer brackets as it is.
func (l *lexer) html() (string, error) {
	depth := 0
	start := l.pos + 1
	for i := l.pos; i < len(l.src); i++ {
		switch l.src[i] {
		case '\n':
			l.line++
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				l.pos = i + 1
				return l.src[start:i], nil
			}
		}
	}
	return "", l.errorf("HTML string without end")
}
