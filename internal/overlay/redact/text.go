package redact

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

var (
	// assignment is a setting with a telling name: PASSWORD=x, "token": "x". The
	// colon needs a quote before or a space behind it, as actions of IAM
	// policies look like secretsmanager:GetSecretValue. The quotes can be escaped, as
	// in JSON inside a text; for the value, see [Redactor.settings].
	assignment = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:password|passwd|passphrase|secret|token|private[_-]?key|api[_-]?key|access[_-]?key|account[_-]?key|auth[_-]?key|signing[_-]?key` +
		`|shared[_-]?key|storage[_-]?key|credentials?|connection[_-]?string)[a-z0-9_.-]*|\b(?:[a-z0-9_.-]*[_.-])?pwd|\b[a-z0-9_.-]*[a-z0-9]_pass)` +
		`(\\*["']?\s*=>?\s*|\\*["']` + space + `:` + space + `|\s*:\s+)(\\+["']|"(?:[^"\\]|\\.)*"|'[^']*'|["'][^\n]*|[^\s"',;&}\])]+)`)
	// option is --password x, or -p with a long name.
	option = regexp.MustCompile(`(?i)(--?[a-z0-9-]*(?:password|passwd|passphrase|secret|token|api-?key|access-?key)[a-z0-9-]*\s+)(\\+["']|"[^"]*"|'[^']*'|[^\s"'-][^\s"']*)`)
	// login is the password in a URL.
	login = regexp.MustCompile(`(:(?:\\*/){2}[^/\s:@"']*:)([^\s/@"']+)(@)`)
	// issued matches credentials with a form of their own, in the second group. The
	// first is what ends the word before: the n of \n does, though it is a letter.
	issued = regexp.MustCompile(`(^|[^A-Za-z0-9_]|\\` + escape + `)((?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|glpat-[A-Za-z0-9_-]{20,}|xox[abeoprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*))`)
	// encoded may be base64.
	encoded = regexp.MustCompile(`[A-Za-z0-9+/_-]{8,}={0,2}`)
	// slashed is the same with slashes, and also plus signs, that are escaped: \/ and
	// \u002b, as some programs write JSON.
	slashed = regexp.MustCompile(`(?:[A-Za-z0-9+/_-]|\\+(?:/|u002[bBfF])){8,}={0,2}`)
	slash   = regexp.MustCompile(`\\+(?:/|u002[fF])`)
	plus    = regexp.MustCompile(`\\+u002[bB]`)
	// escaped is the rest of an escape at the start of a text.
	escaped = regexp.MustCompile(`^` + escape)
	octal   = regexp.MustCompile(`^[0-7]{2,3}`)
)

// escape is what follows the backslash in an escape of JSON or a shell, if it can
// be taken for the beginning of a word.
const escape = `(?:u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8}|x[0-9A-Fa-f]{2}|[0-7]{1,3}|[A-Za-z/])`

// space is space in JSON, also if it is escaped.
const space = `(?:\s|\\+[nrt])*`

const privateKey = "PRIVATE KEY-----"

const (
	// maxDepth is how many layers are looked through: text in base64, texts in
	// JSON inside a text, and values of settings in a text. What is below them is
	// hidden without a look.
	maxDepth = 8
	// maxPlain limits what is unpacked for one text, all layers together, against
	// zip bombs. What does not fit is hidden.
	maxPlain = 4 << 20
	// maxSlashes is behind how many slashes of a word base64 may begin.
	maxSlashes = 12
)

// look says how far the search in one text has got. Whatever looks into a part of
// a text does it with [look.deeper], and not at all at [look.end], so the search
// ends whatever the text is. The zero value is for a text of its own.
type look struct {
	depth int
	left  *int // how many bytes may still be unpacked, for all layers
	// group is what is in this place in values that belong together; see
	// [Redactor.Keys]. A part of a text has none.
	group []graph.Value
}

func (l look) at(key string) look {
	l.group = Below(l.group, key)
	return l
}

func (l look) begin() look {
	if l.left == nil {
		left := maxPlain
		l.left = &left
	}
	return l
}

func (l look) deeper() look { return look{depth: l.depth + 1, left: l.left} }

func (l look) end() bool { return l.depth >= maxDepth }

// decode is [Decode] within the limit. over is set for what exceeds it.
func (l look) decode(s string) (plain string, ok, over bool) {
	plain, size, ok := unpack(s, *l.left+1)
	if size > *l.left {
		*l.left = 0 // or each of many bombs would be unpacked up to the limit
		return "", false, true
	}
	*l.left -= size
	return plain, ok, false
}

// Text returns s without secrets. Text that is JSON stays JSON.
func (r *Redactor) Text(s string) string { return r.text(s, look{}) }

func (r *Redactor) text(s string, l look) string {
	if r.Strict != nil {
		if strings.TrimSpace(s) == "" {
			return s
		}
		return Placeholder
	}
	if r.Show || s == "" || s == Placeholder {
		return s
	}
	l = l.begin()
	if r.whole[strings.TrimSpace(s)] || strings.Contains(s, privateKey) {
		return Placeholder
	}
	// A secret that has the form of JSON or of an assignment has to go first.
	s = r.Known(s)
	if out, ok := r.structured(s, l); ok {
		return out
	}
	if short := shortQuotes(s); short != s && !l.end() {
		if out := r.text(short, l.deeper()); out != short {
			return out
		}
	}
	s = r.recoded(s, l)
	s = r.quoted(s, l)
	s = replaceGroup(issued, s, 2, func(_, v string) string {
		// There is nothing in it to look for, and it would be found again.
		r.tell("", v)
		return Placeholder
	})
	s = replaceGroup(login, s, 2, func(_, v string) string {
		r.report("", graph.Str(v), l)
		return Placeholder
	})
	s = r.shapes(s, l)
	s = r.settings(assignment, 3, s, l)
	s = r.settings(option, 2, s, l)
	// Base64 is often broken into lines, which the search for words below
	// would decode one by one.
	if r.encodes(s, l) {
		return Placeholder
	}
	s = r.lines(s, l)
	if strings.Contains(s, `\`) {
		s = r.tokens(slashed, s, l)
	}
	return r.tokens(encoded, s, l)
}

// tokens hides the words that have a secret in base64.
func (r *Redactor) tokens(words *regexp.Regexp, s string, l look) string {
	whole := strings.TrimSpace(s)
	var b strings.Builder
	last := 0
	for _, m := range words.FindAllStringIndex(s, -1) {
		if words == slashed && !strings.Contains(s[m[0]:m[1]], `\`) {
			continue // nothing is escaped
		}
		for _, from := range starts(s, m[0], m[1]) {
			token := s[from:m[1]]
			if words == slashed {
				token = plus.ReplaceAllString(slash.ReplaceAllString(token, "/"), "+")
			}
			if token != whole && r.encodes(token, l) {
				b.WriteString(s[last:from])
				b.WriteString(Placeholder)
				last = m[1]
				break
			}
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// starts returns where base64 may begin in s[from:to], which has only letters of
// base64. Behind a backslash the first ones can be part of an escape, as in \n or
// \u000a, and one letter too many makes all that follows unreadable. They need not
// be, as in C:\dir, so each way to read them is tried.
//
// A path before it has letters of base64 only, as in first/ZXhwb3J0, so what is
// behind each of the first slashes is tried, too.
func starts(s string, from, to int) []int {
	at := []int{from}
	for i := from; i < to && len(at) <= maxSlashes; i++ {
		if s[i] == '/' && to-i > minPart {
			at = append(at, i+1)
		}
	}
	if from == 0 || s[from-1] != '\\' {
		return at
	}
	at = append(at, from+1)
	for _, re := range []*regexp.Regexp{escaped, octal} {
		if n := len(re.FindString(s[from:min(to, from+9)])); n > 1 {
			for i := 2; i <= n; i++ {
				if i == n || re == octal {
					at = append(at, from+i)
				}
			}
		}
	}
	slices.Sort(at)
	return slices.Compact(at)
}

// encodes reports whether s is an encoded text with a secret in it, or one that is
// too deep or too long to tell.
func (r *Redactor) encodes(s string, l look) bool {
	plain, ok, over := l.decode(s)
	switch {
	case over:
		return true
	case !ok:
		return false
	case l.end():
		return true
	}
	return r.text(plain, l.deeper()) != plain
}

// openPlaceholder is what [assignment] takes for the value in "password=(sensitive)".
const openPlaceholder = "(sensitive"

// isWord is true for values that only switch something.
func isWord(s string) bool {
	switch strings.ToLower(s) {
	case "true", "false", "null", "none", "yes", "no", "string", "required", "optional":
		return true
	}
	return false
}

// Known replaces only secrets that were learnt; it is for text whose words are
// not to be interpreted, such as labels. In strict mode there are none: labels are
// made of names alone, see [Names].
func (r *Redactor) Known(s string) string {
	if r.Show || r.Strict != nil {
		return s
	}
	for _, secret := range r.known {
		if !strings.Contains(Placeholder, secret) {
			s = strings.ReplaceAll(s, secret, Placeholder)
			continue
		}
		// Such as "sensitive", which is not to be found in what stands for others.
		parts := strings.Split(s, Placeholder)
		for i := range parts {
			parts[i] = strings.ReplaceAll(parts[i], secret, Placeholder)
		}
		s = strings.Join(parts, Placeholder)
	}
	return s
}

// structured handles text that is a JSON or Python container, item by item.
func (r *Redactor) structured(s string, l look) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 2 || !strings.ContainsAny(trimmed[:1], "[{") {
		return "", false
	}
	if l.end() {
		return Placeholder, true
	}
	v, err := graph.DecodeJSON([]byte(trimmed))
	python := err != nil
	if python {
		if v, _, err = graph.LiteralEval(trimmed); err != nil {
			return "", false
		}
	}
	switch v.(type) {
	case *graph.Dict, *graph.List:
	default:
		return "", false
	}
	clean := r.value("", v, nil, l.deeper())
	if graph.PyEqual(clean, v) {
		return s, true // keep the layout of what has no secrets
	}
	if python {
		return graph.PyRepr(clean), true
	}
	return string(graph.EncodeJSON(clean, graph.JSONFormat{Compact: true, Unicode: true})), true
}

// replaceGroup replaces what a group matches. f gets the first group, too, which
// is the name of a setting.
func replaceGroup(re *regexp.Regexp, s string, group int, f func(first, text string) string) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		from, to := m[2*group], m[2*group+1]
		b.WriteString(s[last:from])
		b.WriteString(f(s[m[2]:m[3]], s[from:to]))
		last = to
	}
	b.WriteString(s[last:])
	return b.String()
}

// Decode returns the text in base64, also if it is compressed with gzip; of a very
// long one, the beginning. It reports false for anything that does not decode to
// mostly printable text.
func Decode(s string) (string, bool) {
	plain, _, ok := unpack(s, maxPlain)
	return plain, ok
}

// unpack is Decode for at most limit bytes. size is how many there are, if s is a
// text or was compressed.
func unpack(s string, limit int) (plain string, size int, ok bool) {
	s = strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"'`), "=")
	s = strings.NewReplacer("-", "+", "_", "/", "\n", "", "\r", "").Replace(s)
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return "", 0, false
	}
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b, 0x08}) {
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return "", 0, false
		}
		raw, err = io.ReadAll(io.LimitReader(z, int64(limit)))
		size = len(raw)
		if err != nil {
			return "", size, false
		}
	}
	if len(raw) == 0 || !utf8.Valid(raw) {
		return "", size, false
	}
	odd, all := 0, 0
	for _, c := range string(raw) {
		all++
		if !unicode.IsPrint(c) && c != '\n' && c != '\t' && c != '\r' {
			odd++
		}
	}
	if odd*20 > all {
		return "", size, false
	}
	return string(raw), len(raw), true
}
