package redact

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// The rules in this file are for secrets that no single word gives away, but the
// form around them: headers, markup, arguments of programs, blocks of YAML and
// texts in other encodings. Each is as narrow as it has to be to leave ordinary
// descriptions, policies and scripts as they are; see TestOrdinaryTexts.

var (
	// header is the value of an Authorization header, with or without a scheme.
	header = regexp.MustCompile(`(?i)(\bauthorization\\*["']?\s*(?:=>|[:=])\s*\\*["']?)((?:bearer|basic|token|digest|apikey|negotiate|aws4-hmac-sha256)\s+)?([^\s"'\\<>,;]+)`)
	// scheme is a credential behind its scheme alone.
	scheme = regexp.MustCompile(`(?i)(\b(?:bearer|basic)\s+)([A-Za-z0-9._~+/=-]{8,})`)
	// pair is a name and its value in two settings that follow each other: YAML, HCL
	// and attributes of XML.
	pair = regexp.MustCompile(`(?i)(?:\b|_)(?:name|key|variable)\\*["']?\s*(?:=>|[:=])\s*\\*["']?([a-z0-9_.-]+)\\*["']?\s*[,;]?\s*` +
		`(?:-\s+)?\\*["']?(?:value|string_?value|default)\\*["']?\s*(?:=>|[:=])\s*(\\+["']|"(?:[^"\\]|\\.)*"|'[^']*'|[^\s"',;&}\])<>]+)`)
	// element is the start of an element of XML.
	element = regexp.MustCompile(`<([A-Za-z_][\w:.-]*)(?:\s[^<>]*)?>`)
	// argument is an option and its value as two items of a list, in JSON-like code
	// or in YAML.
	argument = regexp.MustCompile(`(?i)(--?[a-z0-9-]*(?:password|passwd|passphrase|secret|token|api-?key|access-?key)[a-z0-9-]*)` +
		`(?:\\*["']\s*,\s*|["']?[ \t]*\n[ \t]*-[ \t]+)(\\+["']|"(?:[^"\\]|\\.)*"|'[^']*'|[^\s"',\]-][^\s"',\]]*)`)
	// client is a program whose option -p is a password. In most others it is a port,
	// a path or a profile.
	client = regexp.MustCompile(`(?:^|[\s;&|(/"'=` + "`" + `])(?:mysql|mysqldump|mysqladmin|mysqlimport|mariadb|mariadb-dump|sshpass|mongo|mongosh|mongodump|mongorestore|(?:docker|podman|az|oc) login)` +
		`(?:\s[^\n;|&]*?)?\s-p\s*("[^"\n]*"|'[^'\n]*'|[^\s"'-][^\s"']*)`)
	// user is the password in curl -u name:password.
	user = regexp.MustCompile(`(?:^|[\s;&|(/"'` + "`" + `])curl\s(?:[^\n;|&]*?\s)?(?:-u|--user)\s*["']?[^\s"':]+:([^\s"']+)`)
	// percent is a word with characters written as in a URL.
	percent = regexp.MustCompile(`[^\s"'<>&=?#]*%[0-9A-Fa-f]{2}[^\s"'<>&=?#]*`)
	entity  = regexp.MustCompile(`&(?:quot|apos|lt|gt|amp|#[0-9]{2,4}|#[xX][0-9A-Fa-f]{2,4});`)

	blockMark = regexp.MustCompile(`^[|>](?:[+-]?[0-9]?|[0-9][+-])$`)
	// another is the start of the next setting behind a comma or semicolon.
	another     = regexp.MustCompile(`^\s*\\*["']?[A-Za-z_][\w .-]*\\*["']?\s*[:=]`)
	encodedLine = regexp.MustCompile(`^[A-Za-z0-9+/_-]{16,}={0,2}$`)
	encodedEnd  = regexp.MustCompile(`^[A-Za-z0-9+/_-]+={0,2}$`)
	encodedTail = regexp.MustCompile(`[A-Za-z0-9+/_-]{4,}$`)
	wordInside  = regexp.MustCompile(`[A-Za-z0-9]`)
	inQuotes    = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'[^']*'`)
	hasDigit    = regexp.MustCompile(`[0-9]`)
)

// passwordClient reports whether an item of a list is one of the programs of client.
func passwordClient(program string) bool {
	program = program[strings.LastIndexByte(program, '/')+1:]
	return slices.Contains([]string{
		"mysql", "mysqldump", "mysqladmin", "mysqlimport", "mariadb", "mariadb-dump", "sshpass", "mongo", "mongosh", "mongodump", "mongorestore",
	}, program)
}

// hide replaces what a group matches by the placeholder, if test agrees to it. The
// text that test gets is without quotes around it.
func (r *Redactor) hide(re *regexp.Regexp, group int, s string, l look, test func(m []string, value string) bool) string {
	var b strings.Builder
	last := 0
	for _, at := range re.FindAllStringSubmatchIndex(s, -1) {
		from, to := at[2*group], at[2*group+1]
		if from < last {
			continue
		}
		m := make([]string, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = s[at[2*i]:at[2*i+1]]
			}
		}
		v := m[group]
		if first := strings.TrimLeft(v, `\`); len(first) < len(v) && (first == `"` || first == `'`) {
			v, to = escapedText(s, from)
		}
		bare := strings.Trim(v, `"'`)
		if noSecret(bare) || !test(m, bare) {
			continue
		}
		r.report("", graph.Str(bare), l)
		b.WriteString(s[last:from])
		b.WriteString(Placeholder)
		last = to
	}
	b.WriteString(s[last:])
	return b.String()
}

// noSecret is true for what stands in the place of a value but is none: nothing, a
// variable, a word that switches something.
func noSecret(bare string) bool {
	return bare == "" || bare == "=" || bare == Placeholder || bare == openPlaceholder || strings.HasPrefix(bare, "${") ||
		strings.HasPrefix(bare, "$") && !hasDigit.MatchString(bare) || arn.MatchString(bare) || isWord(bare)
}

func always([]string, string) bool { return true }

// shapes applies the rules for forms.
func (r *Redactor) shapes(s string, l look) string {
	if strings.Contains(strings.ToLower(s), "authorization") {
		s = r.hide(header, 3, s, l, func(m []string, v string) bool {
			// Without a scheme it can be a word, such as authorization = "NONE".
			return m[2] != "" || hasDigit.MatchString(v) && len(v) >= 8 || len(v) >= 32
		})
	}
	s = r.hide(scheme, 2, s, l, func(_ []string, v string) bool { return hasDigit.MatchString(v) })
	s = r.hide(pair, 2, s, l, func(m []string, _ string) bool { return SecretName(m[1]) })
	s = r.hide(client, 1, s, l, func(m []string, v string) bool { return !strings.HasPrefix(v, "ort") || strings.Contains(m[0], "-p ") })
	s = r.hide(user, 1, s, l, always)
	s = r.hide(argument, 2, s, l, always)
	return r.elements(s)
}

// elements hides what is in elements of XML that are named like secrets, elements in
// them included. A name in brackets alone, as in "ssh <password>", has nothing in it.
func (r *Redactor) elements(s string) string {
	var b strings.Builder
	last := 0
	open := map[string]bool{} // names that nothing closes from here on
	for _, m := range element.FindAllStringSubmatchIndex(s, -1) {
		if m[0] < last || s[m[1]-2] == '/' {
			continue
		}
		name := s[m[2]:m[3]]
		if !SecretName(name[strings.LastIndexByte(name, ':')+1:]) {
			continue
		}
		n := -1
		if !open[name] {
			n = strings.Index(s[m[1]:], "</"+name)
		}
		if n < 0 {
			open[name] = true
			continue
		}
		inside := s[m[1] : m[1]+n]
		if bare := strings.TrimSpace(inside); noSecret(bare) {
			continue
		} else if !strings.Contains(bare, "<") {
			r.report(name, graph.Str(html.UnescapeString(bare)), look{depth: maxDepth})
		}
		b.WriteString(s[last:m[1]])
		b.WriteString(Placeholder)
		last = m[1] + n
	}
	b.WriteString(s[last:])
	return b.String()
}

// recoded looks at a text as it is without the entities of HTML and the escapes of
// URLs. What has a secret behind them is written anew, or hidden.
func (r *Redactor) recoded(s string, l look) string {
	if entity.MatchString(s) {
		plain := html.UnescapeString(s)
		if plain != s {
			if !l.spend(len(plain)) {
				return Placeholder
			}
			if clean := r.text(plain, l.deeper()); clean != plain {
				s = html.EscapeString(clean)
			}
		}
	}
	if !strings.Contains(s, "%") {
		return s
	}
	return percent.ReplaceAllStringFunc(s, func(word string) string {
		plain, err := url.PathUnescape(word)
		if err != nil || plain == word {
			return word
		}
		if !l.spend(len(plain)) || r.text(plain, l.deeper()) != plain {
			return Placeholder
		}
		return word
	})
}

// spend takes from what may still be unpacked. It reports false if there is not
// enough left or the search is too deep already.
func (l look) spend(n int) bool {
	if l.end() || n > *l.left {
		return false
	}
	*l.left -= n
	return true
}

// more returns where the value of a setting really ends, if the rule for words
// stopped at to. name is that of the setting, and from where the value begins.
func more(name, s string, from, to int) int {
	switch v := s[from:to]; {
	case v == "":
		return to
	case v[0] == '[' || v[0] == '{':
		return bracketEnd(s, from)
	case v[0] == '"' || v[0] == '\'':
		return to
	case blockMark.MatchString(v) && (to == len(s) || s[to] == '\n' || s[to] == '\r'):
		return blockEnd(s, from, to)
	}
	connection := strings.Contains(strings.ReplaceAll(snake(name), "_", ""), "connectionstring")
	for to < len(s) && strings.IndexByte(",;&})]", s[to]) >= 0 {
		rest := s[to+1:]
		if n := strings.IndexAny(rest, " \t\r\n\"'\\"); n >= 0 {
			rest = rest[:n]
		}
		if !connection && another.MatchString(rest) {
			break
		}
		word := strings.TrimLeft(rest, ",;&})]")
		if word == "" { // the end of a sentence, a call or a list
			break
		}
		to += 1 + len(rest) - len(word)
		for to < len(s) && strings.IndexByte(" \t\r\n\"'\\,;&})]", s[to]) < 0 {
			to++
		}
	}
	return to
}

// bracketEnd is the end of a list or object, or of the text if it has none.
func bracketEnd(s string, from int) int {
	depth, quote := 0, byte(0)
	for i := from; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

// blockEnd is the end of the lines that are further to the right than the one with
// from, behind the line that to is in.
func blockEnd(s string, from, to int) int {
	start := strings.LastIndexByte(s[:from], '\n') + 1
	indent := margin(s[start:])
	listed := strings.HasPrefix(s[start+indent:], "- ") // the name is in the item of a list
	for strings.HasPrefix(s[start+indent:], "- ") {
		indent += 2 + margin(s[start+indent+2:])
	}
	end := to
	for at := to; ; {
		n := strings.IndexByte(s[at:], '\n')
		if n < 0 {
			return end
		}
		at += n + 1
		line := s[at:]
		if n := strings.IndexByte(line, '\n'); n >= 0 {
			line = line[:n]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		item := !listed && margin(line) == indent && strings.HasPrefix(line[indent:], "- ")
		if margin(line) <= indent && !item {
			return end
		}
		end = at + len(strings.TrimRight(line, " \t\r"))
	}
}

func margin(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

// onlyNames reports whether a list or object has nothing in it that could be a
// secret: only references, ARNs and switches.
func onlyNames(container string) bool {
	for _, q := range inQuotes.FindAllString(container, -1) {
		if couldBeSecret(graph.Str(strings.Trim(q, `"'`))) {
			return false
		}
	}
	bare := inQuotes.ReplaceAllString(container, "")
	return !wordInside.MatchString(bare)
}

// lines hides base64 that is broken into lines and stands among other text.
func (r *Redactor) lines(s string, l look) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	lines := strings.Split(s, "\n")
	changed := false
	for i := 0; i < len(lines); i++ {
		width := len(strings.TrimSpace(lines[i]))
		if !encodedLine.MatchString(strings.TrimSpace(lines[i])) {
			continue
		}
		end := i + 1
		for end < len(lines) && len(strings.TrimSpace(lines[end])) == width && encodedLine.MatchString(strings.TrimSpace(lines[end])) {
			end++
		}
		join := func(from, to int) string {
			var b strings.Builder
			for _, line := range lines[from:to] {
				b.WriteString(strings.TrimSpace(line))
			}
			return b.String()
		}
		head := ""
		if i > 0 { // it can begin behind the name of a setting
			head = encodedTail.FindString(strings.TrimSpace(lines[i-1]))
		}
		tail := end
		if end < len(lines) && len(strings.TrimSpace(lines[end])) < width && encodedEnd.MatchString(strings.TrimSpace(lines[end])) {
			tail++
		}
		for _, try := range []struct {
			head string
			end  int
		}{{"", tail}, {"", end}, {head, tail}, {head, end}} {
			if try.end-i+min(len(try.head), 1) < 2 || !r.encodes(try.head+join(i, try.end), l) {
				continue
			}
			if try.head != "" {
				before := strings.TrimRight(lines[i-1], " \t\r")
				lines[i-1] = before[:len(before)-len(try.head)] + Placeholder
				lines[i] = ""
			} else {
				lines[i] = lines[i][:margin(lines[i])] + Placeholder
			}
			for j := i + 1; j < try.end; j++ {
				lines[j] = ""
			}
			changed, end = true, try.end
			break
		}
		i = end - 1
	}
	if !changed {
		return s
	}
	return strings.Join(lines, "\n")
}
