package redact

import (
	"encoding/json"
	"math/bits"
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// A text inside a JSON string has its quotes escaped, once for each string around
// it: \" is one level, \\\" two, and 2^n-1 backslashes are n. What the rules say
// about names and values holds on each level.

// settings hides the values of settings that re finds: assignments and options. The
// first group is the name, and the given one the value, or only its first quote if
// that is escaped.
func (r *Redactor) settings(re *regexp.Regexp, value int, s string, l look) string {
	var b strings.Builder
	pos := 0
	for {
		m := re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			b.WriteString(s[pos:])
			return b.String()
		}
		name, from, to := s[pos+m[2]:pos+m[3]], pos+m[2*value], pos+m[2*value+1]
		v := s[from:to]
		if first := strings.TrimLeft(v, `\`); len(first) < len(v) && (first == `"` || first == `'`) {
			v, to = escapedText(s, from)
		} else if to < len(s) && (s[to] == '"' || s[to] == '\'') && first == v {
			// The quote behind belongs to a text around it, and so do its backslashes.
			v = strings.TrimRight(v, `\`)
			to = from + len(v)
		}
		hidden, bare := false, strings.Trim(v, `"'`)
		if re == assignment {
			line, sep := pos+m[2], s[pos+m[4]:pos+m[5]]
			switch {
			case strings.Contains(sep, ">") && bare == v:
				// name => word is a function in many languages.
				v, bare = "", ""
			case strings.Contains(sep, "\n") && strings.HasPrefix(strings.TrimLeft(sep, " \t"), ":"):
				// YAML: what is below the name, or the next setting if there is nothing.
				if end := blockEnd(s, line, pos+m[5]-len(sep)); end > from {
					hidden, to = true, end
				} else if another.MatchString(s[from:]) {
					v, bare, to = "", "", from
				}
			case (name == "PWD" || name == "pwd") && strings.IndexAny(v, "/~.") == 0:
				v, bare = "", "" // the working directory of a shell
			case v != "" && bare == v && v == s[from:to]:
				to = more(name, s, from, to)
				if v = s[from:to]; v[0] == '[' || v[0] == '{' {
					bare, hidden = "", !onlyNames(v)
				}
			}
		}
		b.WriteString(s[pos:from])
		switch {
		case hidden:
			b.WriteString(Placeholder)
		case strings.HasPrefix(v, "=") || noSecret(bare):
			b.WriteString(s[from:to])
		default:
			r.report(name, graph.Str(v), l)
			b.WriteString(Placeholder)
		}
		pos = to
	}
}

// escapedText reads the text between escaped quotes that begins at from. It returns
// the text as it is, without any escapes, and where it ends in s. One that
// has no end goes to the end of the line.
func escapedText(s string, from int) (text string, end int) {
	slashes := run(s, from)
	quote := s[from+slashes]
	start := from + slashes + 1
	text = ""
	for i := start; ; {
		n := strings.IndexByte(s[i:], quote)
		if n < 0 {
			end = len(s)
			if n := strings.IndexByte(s[start:], '\n'); n >= 0 {
				end = start + n
			}
			text = s[start:end]
			break
		}
		i += n + 1
		before := i - 1
		for before > start && s[before-1] == '\\' {
			before--
		}
		if have := i - 1 - before; closes(have, slashes) {
			text, end = s[start:i-1-slashes], i
			break
		} else if have < slashes { // the text around it ends
			text, end = s[start:before], before
			break
		}
	}
	for range 1 + bits.Len(uint(slashes)) {
		plain, ok := unescape(text)
		if !ok {
			break
		}
		text = plain
	}
	return text, end
}

// run counts the backslashes from i on.
func run(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '\\' {
		n++
	}
	return n
}

// closes reports whether a quote behind so many backslashes ends a text that began
// with one behind want. More can be backslashes of the text, twice as many for each
// as an escaped quote has.
func closes(have, want int) bool {
	if want&(want+1) != 0 {
		return have == want // of no level
	}
	return have%(2*(want+1)) == want
}

// codedQuote is a quote as some programs write it in JSON.
var codedQuote = regexp.MustCompile(`\\+u0022`)

// shortQuotes writes \u0022 as \", on its level: there it has 2^(n-1) backslashes.
func shortQuotes(s string) string {
	return codedQuote.ReplaceAllStringFunc(s, func(code string) string {
		n := run(code, 0)
		if n&(n-1) != 0 {
			return code
		}
		return strings.Repeat(`\`, 2*n-1) + `"`
	})
}

var controls = strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`, "\b", `\b`, "\f", `\f`) //nolint:gochecknoglobals // never changes, and is safe for concurrent use

// unescape takes one level away. It fails if s is not the inside of a JSON string.
func unescape(s string) (string, bool) {
	if !strings.Contains(s, `\`) {
		return s, true
	}
	var out string
	err := json.Unmarshal([]byte(`"`+controls.Replace(s)+`"`), &out)
	return out, err == nil
}

var (
	quotes = strings.NewReplacer(`\`, `\\`, `"`, `\"`) //nolint:gochecknoglobals // never changes, and is safe for concurrent use
	// uncontrolled is the reverse of controls.
	uncontrolled = strings.NewReplacer(`\\`, `\\`, `\n`, "\n", `\r`, "\r", `\t`, "\t", `\b`, "\b", `\f`, "\f") //nolint:gochecknoglobals // never changes, and is safe for concurrent use
)

// container is the beginning of an object or list, whose quotes can be escaped.
var container = regexp.MustCompile(`[\[{](?:\s|\\+[nrt]|[\[{])*\\*"`)

// quoted looks into the JSON that stands anywhere in a text, also with escaped quotes, as
// [Redactor.structured] does it for a text that is JSON, and writes it with the
// same escapes. What is no complete JSON is left to the rules for words.
func (r *Redactor) quoted(s string, l look) string {
	var b strings.Builder
	last, pos := 0, 0
	for {
		m := container.FindStringIndex(s[pos:])
		if m == nil {
			b.WriteString(s[last:])
			return b.String()
		}
		from, first := pos+m[0], pos+m[1]-1
		slashes := 0
		for first > slashes && s[first-slashes-1] == '\\' {
			slashes++
		}
		var found [][2]int
		found, pos = containers(s, from, slashes)
		if slashes&(slashes+1) != 0 {
			continue
		}
		for _, f := range found {
			piece := s[f[0]:f[1]]
			if clean := r.unquoted(piece, bits.Len(uint(slashes)), l); clean != piece {
				b.WriteString(s[last:f[0]])
				b.WriteString(clean)
				last = f[1]
			}
		}
	}
}

// unquoted is a piece of JSON, so many levels deep, without secrets.
func (r *Redactor) unquoted(piece string, levels int, l look) string {
	l.depth += levels
	if l.depth >= maxDepth {
		return Placeholder
	}
	plain := piece
	for range levels {
		var ok bool
		if plain, ok = unescape(plain); !ok {
			return piece
		}
	}
	short := false
	if _, err := graph.DecodeJSON([]byte(plain)); err != nil {
		// A line break in a text is often escaped once too little.
		plain, short = controls.Replace(plain), true
		if _, err := graph.DecodeJSON([]byte(plain)); err != nil {
			return piece
		}
	}
	clean, ok := r.structured(plain, l)
	if !ok || clean == plain {
		return piece
	}
	if clean == Placeholder {
		return clean
	}
	if short {
		clean = uncontrolled.Replace(clean)
	}
	for range levels {
		clean = controls.Replace(quotes.Replace(clean))
	}
	return clean
}

// containers returns the outermost complete objects and lists from a bracket on,
// whose quotes are behind so many backslashes, and where it stopped to look: behind
// the first of them, or where the text around ends.
func containers(s string, from, slashes int) (found [][2]int, stop int) {
	var open []int
	inText := false
	for i := from; i < len(s); {
		n := run(s, i)
		if i+n == len(s) {
			break
		}
		switch c := s[i+n]; {
		case c == '"' && (n < slashes || !inText && n != slashes):
			return found, i + n + 1
		case c == '"':
			if !inText || closes(n, slashes) {
				inText = !inText
			}
		case inText || n > 0:
		case c == '{' || c == '[':
			open = append(open, i)
		case (c == '}' || c == ']') && len(open) > 0:
			start := open[len(open)-1]
			open = open[:len(open)-1]
			for len(found) > 0 && found[len(found)-1][0] > start {
				found = found[:len(found)-1]
			}
			found = append(found, [2]int{start, i + 1})
			if len(open) == 0 {
				return found, i + 1
			}
		}
		i += n + 1
	}
	return found, len(s)
}
