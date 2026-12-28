package annot

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The scanner is a port of PyYAML 6.0.3's scanner.py (MIT license, Copyright
// (c) 2017-2021 Ingy döt Net, 2006-2016 Kirill Simonov): it turns text into
// tokens, with KEY tokens put in afterwards where a ":" shows that what came
// before was a key.

// mark is a position, counted from 0.
type mark struct{ line, column int }

// tokenKind is the token's name in error messages.
type tokenKind string

const (
	tokStreamEnd    tokenKind = "<stream end>"
	tokDirective    tokenKind = "<directive>"
	tokDocStart     tokenKind = "<document start>"
	tokDocEnd       tokenKind = "<document end>"
	tokBlockSeq     tokenKind = "<block sequence start>"
	tokBlockMap     tokenKind = "<block mapping start>"
	tokBlockEnd     tokenKind = "<block end>"
	tokFlowSeq      tokenKind = "["
	tokFlowSeqEnd   tokenKind = "]"
	tokFlowMap      tokenKind = "{"
	tokFlowMapEnd   tokenKind = "}"
	tokKey          tokenKind = "?"
	tokValue        tokenKind = ":"
	tokBlockEntry   tokenKind = "-"
	tokFlowEntry    tokenKind = ","
	tokAlias        tokenKind = "<alias>"
	tokAnchor       tokenKind = "<anchor>"
	tokTag          tokenKind = "<tag>"
	tokScalar       tokenKind = "<scalar>"
	yamlBreaks                = "\r\n\u0085\u2028\u2029"
	yamlEnd                   = "\x00" + yamlBreaks
	yamlEndOrSpace            = " " + yamlEnd
	yamlEndOrBlank            = "\t " + yamlEnd
	maxSimpleKeyLen           = 1024
)

type token struct {
	kind       tokenKind
	start, end mark
	// value is a scalar's text, the name of an anchor, alias or directive, or a
	// tag's suffix.
	value string
	plain bool
	// handle is a tag's handle; hasHandle is false for "!<...>" and "!".
	handle    string
	hasHandle bool
	// args are a directive's: handle and prefix, or major and minor version.
	args [2]string
}

type simpleKey struct {
	number, index int
	required      bool
	mark          mark
}

type scanner struct {
	text  []rune // ends in NUL, which cannot occur before
	index int
	pos   mark

	done         bool
	flowLevel    int
	tokens       []token
	taken        int
	indent       int
	indents      []int
	allowKey     bool
	possibleKeys map[int]simpleKey // by flow level
}

func newScanner(text string) *scanner {
	s := &scanner{indent: -1, allowKey: true, possibleKeys: map[int]simpleKey{}}
	for i, r := range []rune(text) {
		printable := r == '\t' || r == '\n' || r == '\r' || r >= ' ' && r <= '~' || r == 0x85 ||
			r >= 0xa0 && r <= 0xd7ff || r >= 0xe000 && r <= 0xfffd || r >= 0x10000
		if !printable {
			panic(thrown{&YAMLError{
				problem:  fmt.Sprintf("unacceptable character #x%04x: special characters are not allowed", r),
				position: &i,
			}})
		}
		s.text = append(s.text, r)
	}
	s.text = append(s.text, 0)
	return s
}

func isIn(r rune, set string) bool { return strings.ContainsRune(set, r) }

func isWordRune(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '-' || r == '_'
}

func isHexRune(r rune) bool { return isIn(r, "0123456789ABCDEFabcdef") }

func (s *scanner) peek(n int) rune {
	if s.index+n >= len(s.text) {
		return 0
	}
	return s.text[s.index+n]
}

func (s *scanner) prefix(n int) string {
	return string(s.text[s.index:min(s.index+n, len(s.text))])
}

func (s *scanner) forward(n int) {
	for range n {
		r := s.text[s.index]
		s.index++
		if isIn(r, "\n\u0085\u2028\u2029") || r == '\r' && s.peek(0) != '\n' {
			s.pos.line++
			s.pos.column = 0
		} else if r != '\ufeff' {
			s.pos.column++
		}
	}
}

// take returns the next n characters and moves past them.
func (s *scanner) take(n int) string {
	text := s.prefix(n)
	s.forward(n)
	return text
}

// fail stops at the current position.
func (s *scanner) fail(context string, start *mark, format string, args ...any) {
	at := s.pos
	failYAML(context, start, &at, format, args...)
}

// next returns the next token without taking it.
func (s *scanner) next() token {
	for s.needMore() {
		s.fetch()
	}
	if len(s.tokens) == 0 { // after the end
		return token{kind: tokStreamEnd, start: s.pos, end: s.pos}
	}
	return s.tokens[0]
}

func (s *scanner) get() token {
	t := s.next()
	if len(s.tokens) > 0 {
		s.tokens = s.tokens[1:]
		s.taken++
	}
	return t
}

func (s *scanner) nextIs(kinds ...tokenKind) bool {
	k := s.next().kind
	for _, want := range kinds {
		if k == want {
			return true
		}
	}
	return false
}

func (s *scanner) needMore() bool {
	if s.done {
		return false
	}
	if len(s.tokens) == 0 {
		return true
	}
	s.dropStaleKeys()
	for _, k := range s.possibleKeys {
		if k.number == s.taken {
			return true
		}
	}
	return false
}

func (s *scanner) fetch() {
	s.skipToToken()
	s.dropStaleKeys()
	s.unwind(s.pos.column)
	ch := s.peek(0)
	spaceNext := isIn(s.peek(1), yamlEndOrBlank)
	switch {
	case ch == 0:
		s.unwind(-1)
		s.dropKey()
		s.allowKey = false
		s.possibleKeys = map[int]simpleKey{}
		s.add(token{kind: tokStreamEnd, start: s.pos, end: s.pos})
		s.done = true
	case ch == '%' && s.pos.column == 0:
		s.unwind(-1)
		s.dropKey()
		s.allowKey = false
		s.add(s.scanDirective())
	case ch == '-' && s.pos.column == 0 && s.atDocumentMarker("---"):
		s.fetchDocumentMarker(tokDocStart)
	case ch == '.' && s.pos.column == 0 && s.atDocumentMarker("..."):
		s.fetchDocumentMarker(tokDocEnd)
	case ch == '[' || ch == '{':
		s.saveKey()
		s.flowLevel++
		s.allowKey = true
		s.indicator(tokenKind(ch))
	case ch == ']' || ch == '}':
		s.dropKey()
		s.flowLevel--
		s.allowKey = false
		s.indicator(tokenKind(ch))
	case ch == ',':
		s.allowKey = true
		s.dropKey()
		s.indicator(tokFlowEntry)
	case ch == '-' && spaceNext:
		s.startBlock(tokBlockSeq, "sequence entries are not allowed here")
		s.allowKey = true
		s.dropKey()
		s.indicator(tokBlockEntry)
	case ch == '?' && (s.flowLevel != 0 || spaceNext):
		s.startBlock(tokBlockMap, "mapping keys are not allowed here")
		s.allowKey = s.flowLevel == 0
		s.dropKey()
		s.indicator(tokKey)
	case ch == ':' && (s.flowLevel != 0 || spaceNext):
		s.fetchValue()
	case ch == '*':
		s.fetchContent(func() token { return s.scanAnchor(tokAlias) })
	case ch == '&':
		s.fetchContent(func() token { return s.scanAnchor(tokAnchor) })
	case ch == '!':
		s.fetchContent(s.scanTag)
	case (ch == '|' || ch == '>') && s.flowLevel == 0:
		s.allowKey = true
		s.dropKey()
		s.add(s.scanBlockScalar(ch == '>'))
	case ch == '\'' || ch == '"':
		s.fetchContent(func() token { return s.scanQuoted(ch) })
	case !isIn(ch, yamlEndOrBlank+"-?:,[]{}#&*!|>'\"%@`") ||
		!spaceNext && (ch == '-' || s.flowLevel == 0 && isIn(ch, "?:")):
		s.fetchContent(s.scanPlain)
	default:
		s.fail("while scanning for the next token", nil, "found character %s that cannot start any token", quoted(string(ch)))
	}
}

func (s *scanner) add(t token) { s.tokens = append(s.tokens, t) }

// indicator adds the token of a single character.
func (s *scanner) indicator(kind tokenKind) {
	start := s.pos
	s.forward(1)
	s.add(token{kind: kind, start: start, end: s.pos})
}

func (s *scanner) fetchContent(scan func() token) {
	s.saveKey()
	s.allowKey = false
	s.add(scan())
}

func (s *scanner) atDocumentMarker(marker string) bool {
	return s.prefix(3) == marker && isIn(s.peek(3), yamlEndOrBlank)
}

func (s *scanner) fetchDocumentMarker(kind tokenKind) {
	s.unwind(-1)
	s.dropKey()
	s.allowKey = false
	start := s.pos
	s.forward(3)
	s.add(token{kind: kind, start: start, end: s.pos})
}

// startBlock opens a block collection at this column if none is open there.
func (s *scanner) startBlock(kind tokenKind, notAllowed string) {
	if s.flowLevel != 0 {
		return
	}
	if !s.allowKey {
		s.fail("", nil, "%s", notAllowed)
	}
	if s.addIndent(s.pos.column) {
		s.add(token{kind: kind, start: s.pos, end: s.pos})
	}
}

func (s *scanner) fetchValue() {
	if key, ok := s.possibleKeys[s.flowLevel]; ok {
		delete(s.possibleKeys, s.flowLevel)
		at := key.number - s.taken
		s.insert(at, token{kind: tokKey, start: key.mark, end: key.mark})
		if s.flowLevel == 0 && s.addIndent(key.mark.column) {
			s.insert(at, token{kind: tokBlockMap, start: key.mark, end: key.mark})
		}
		s.allowKey = false
	} else {
		s.startBlock(tokBlockMap, "mapping values are not allowed here")
		s.allowKey = s.flowLevel == 0
		s.dropKey()
	}
	s.indicator(tokValue)
}

func (s *scanner) insert(at int, t token) {
	s.tokens = append(s.tokens[:at:at], append([]token{t}, s.tokens[at:]...)...)
}

func (s *scanner) failKey(k simpleKey) {
	s.fail("while scanning a simple key", &k.mark, "could not find expected ':'")
}

// dropStaleKeys forgets keys that can no longer be one: a simple key is on one
// line and not too long. Only a key outside of flow collections can be
// required, so the order of the map does not matter.
func (s *scanner) dropStaleKeys() {
	for level, k := range s.possibleKeys {
		if k.mark.line != s.pos.line || s.index-k.index > maxSimpleKeyLen {
			if k.required {
				s.failKey(k)
			}
			delete(s.possibleKeys, level)
		}
	}
}

func (s *scanner) saveKey() {
	required := s.flowLevel == 0 && s.indent == s.pos.column
	if s.allowKey {
		s.dropKey()
		s.possibleKeys[s.flowLevel] = simpleKey{
			number: s.taken + len(s.tokens), index: s.index, required: required, mark: s.pos,
		}
	}
}

func (s *scanner) dropKey() {
	if k, ok := s.possibleKeys[s.flowLevel]; ok {
		if k.required {
			s.failKey(k)
		}
		delete(s.possibleKeys, s.flowLevel)
	}
}

func (s *scanner) unwind(column int) {
	if s.flowLevel != 0 {
		return
	}
	for s.indent > column {
		s.indent = s.indents[len(s.indents)-1]
		s.indents = s.indents[:len(s.indents)-1]
		s.add(token{kind: tokBlockEnd, start: s.pos, end: s.pos})
	}
}

func (s *scanner) addIndent(column int) bool {
	if s.indent >= column {
		return false
	}
	s.indents = append(s.indents, s.indent)
	s.indent = column
	return true
}

func (s *scanner) skipSpaces() {
	for s.peek(0) == ' ' {
		s.forward(1)
	}
}

func (s *scanner) skipComment() {
	if s.peek(0) == '#' {
		for !isIn(s.peek(0), yamlEnd) {
			s.forward(1)
		}
	}
}

func (s *scanner) skipToToken() {
	if s.index == 0 && s.peek(0) == '\ufeff' {
		s.forward(1)
	}
	for {
		s.skipSpaces()
		s.skipComment()
		if s.lineBreak() == "" {
			return
		}
		if s.flowLevel == 0 {
			s.allowKey = true
		}
	}
}

// lineBreak takes a line break, if there is one, and returns it normalized.
func (s *scanner) lineBreak() string {
	switch ch := s.peek(0); {
	case ch == '\r' && s.peek(1) == '\n':
		s.forward(2)
		return "\n"
	case isIn(ch, "\r\n\u0085"):
		s.forward(1)
		return "\n"
	case isIn(ch, "\u2028\u2029"):
		s.forward(1)
		return string(ch)
	}
	return ""
}

const expectedAlnum = "expected alphabetic or numeric character, but found %s"

func (s *scanner) found(n int) string { return quoted(string(s.peek(n))) }

func (s *scanner) scanWord(context string, start *mark) string {
	n := 0
	for isWordRune(s.peek(n)) {
		n++
	}
	if n == 0 {
		s.fail(context, start, expectedAlnum, s.found(0))
	}
	return s.take(n)
}

func (s *scanner) scanDirective() token {
	const context = "while scanning a directive"
	start := s.pos
	expect := func(set, format string) {
		if !isIn(s.peek(0), set) {
			s.fail(context, &start, format, s.found(0))
		}
	}
	number := func() string {
		n := 0
		for s.peek(n) >= '0' && s.peek(n) <= '9' {
			n++
		}
		if n == 0 {
			s.fail(context, &start, "expected a digit, but found %s", s.found(0))
		}
		return s.take(n)
	}
	s.forward(1)
	t := token{kind: tokDirective, start: start, value: s.scanWord(context, &start)}
	expect(yamlEndOrSpace, expectedAlnum)
	switch t.value {
	case "YAML":
		s.skipSpaces()
		t.args[0] = number()
		expect(".", "expected a digit or '.', but found %s")
		s.forward(1)
		t.args[1] = number()
		expect(yamlEndOrSpace, "expected a digit or ' ', but found %s")
	case "TAG":
		s.skipSpaces()
		t.args[0] = s.scanTagHandle("directive", start)
		expect(" ", "expected ' ', but found %s")
		s.skipSpaces()
		t.args[1] = s.scanTagURI("directive", start)
		expect(yamlEndOrSpace, "expected ' ', but found %s")
	default:
		for !isIn(s.peek(0), yamlEnd) {
			s.forward(1)
		}
	}
	t.end = s.pos
	s.skipSpaces()
	s.skipComment()
	expect(yamlEnd, "expected a comment or a line break, but found %s")
	s.lineBreak()
	return t
}

func (s *scanner) scanAnchor(kind tokenKind) token {
	context := "while scanning an anchor"
	if kind == tokAlias {
		context = "while scanning an alias"
	}
	start := s.pos
	s.forward(1)
	name := s.scanWord(context, &start)
	if !isIn(s.peek(0), yamlEndOrBlank+"?:,]}%@`") {
		s.fail(context, &start, expectedAlnum, s.found(0))
	}
	return token{kind: kind, start: start, end: s.pos, value: name}
}

func (s *scanner) scanTag() token {
	start := s.pos
	t := token{kind: tokTag, start: start}
	switch ch := s.peek(1); {
	case ch == '<':
		s.forward(2)
		t.value = s.scanTagURI("tag", start)
		if s.peek(0) != '>' {
			s.fail("while parsing a tag", &start, "expected '>', but found %s", s.found(0))
		}
		s.forward(1)
	case isIn(ch, yamlEndOrBlank):
		t.value = "!"
		s.forward(1)
	default:
		t.hasHandle, t.handle = true, "!"
		n := 1
		for !isIn(s.peek(n), yamlEndOrSpace) && s.peek(n) != '!' {
			n++
		}
		if s.peek(n) == '!' {
			t.handle = s.scanTagHandle("tag", start)
		} else {
			s.forward(1)
		}
		t.value = s.scanTagURI("tag", start)
	}
	if !isIn(s.peek(0), yamlEndOrSpace) {
		s.fail("while scanning a tag", &start, "expected ' ', but found %s", s.found(0))
	}
	t.end = s.pos
	return t
}

func (s *scanner) scanTagHandle(name string, start mark) string {
	context := "while scanning a " + name
	if s.peek(0) != '!' {
		s.fail(context, &start, "expected '!', but found %s", s.found(0))
	}
	n := 1
	if s.peek(n) != ' ' {
		for isWordRune(s.peek(n)) {
			n++
		}
		if s.peek(n) != '!' {
			ch := s.found(n)
			s.forward(n)
			s.fail(context, &start, "expected '!', but found %s", ch)
		}
		n++
	}
	return s.take(n)
}

func (s *scanner) scanTagURI(name string, start mark) string {
	var uri strings.Builder
	for {
		ch := s.peek(0)
		if ch == '%' {
			uri.WriteString(s.scanURIEscapes(name, start))
		} else if ch != 0 && (isWordRune(ch) || isIn(ch, ";/?:@&=+$,.!~*'()[]")) {
			uri.WriteString(s.take(1))
		} else {
			break
		}
	}
	if uri.Len() == 0 {
		s.fail("while parsing a "+name, &start, "expected URI, but found %s", s.found(0))
	}
	return uri.String()
}

func (s *scanner) scanURIEscapes(name string, start mark) string {
	context := "while scanning a " + name
	at := s.pos
	var bytes []byte
	for s.peek(0) == '%' {
		s.forward(1)
		for k := range 2 {
			if !isHexRune(s.peek(k)) {
				s.fail(context, &start, "expected URI escape sequence of 2 hexadecimal numbers, but found %s", s.found(k))
			}
		}
		bytes = append(bytes, byte(hexValue(s.take(2)))) //nolint:gosec // G115: two digits
	}
	if !utf8.Valid(bytes) {
		failYAML(context, &start, &at, "the escaped bytes are not valid UTF-8")
	}
	return string(bytes)
}

// hexValue reads up to eight hexadecimal digits.
func hexValue(digits string) uint32 {
	var n uint32
	for _, r := range strings.ToLower(digits) {
		n = n<<4 + uint32(strings.IndexRune("0123456789abcdef", r)) //nolint:gosec // G115: the caller checked the digits
	}
	return n
}

func (s *scanner) scanBlockScalar(folded bool) token {
	const context = "while scanning a block scalar"
	start := s.pos
	s.forward(1)

	// Indicators: how to end ("+", "-") and how much to indent, in any order.
	chomp, increment := rune(0), 0
	readChomp := func() bool {
		if !isIn(s.peek(0), "+-") {
			return false
		}
		chomp = s.peek(0)
		s.forward(1)
		return true
	}
	readIncrement := func() bool {
		if ch := s.peek(0); ch < '0' || ch > '9' {
			return false
		}
		increment = int(s.peek(0) - '0')
		if increment == 0 {
			s.fail(context, &start, "expected indentation indicator in the range 1-9, but found 0")
		}
		s.forward(1)
		return true
	}
	if readChomp() {
		readIncrement()
	} else if readIncrement() {
		readChomp()
	}
	if !isIn(s.peek(0), yamlEndOrSpace) {
		s.fail(context, &start, "expected chomping or indentation indicators, but found %s", s.found(0))
	}
	s.skipSpaces()
	s.skipComment()
	if !isIn(s.peek(0), yamlEnd) {
		s.fail(context, &start, "expected a comment or a line break, but found %s", s.found(0))
	}
	s.lineBreak()

	indent := max(s.indent+1, 1)
	var breaks []string
	end := s.pos
	if increment == 0 {
		deepest := 0
		for isIn(s.peek(0), " "+yamlBreaks) {
			if s.peek(0) != ' ' {
				breaks = append(breaks, s.lineBreak())
				end = s.pos
			} else {
				s.forward(1)
				deepest = max(deepest, s.pos.column)
			}
		}
		indent = max(indent, deepest)
	} else {
		indent += increment - 1
		breaks, end = s.blockBreaks(indent)
	}

	var text strings.Builder
	lineBreak := ""
	for s.pos.column == indent && s.peek(0) != 0 {
		text.WriteString(strings.Join(breaks, ""))
		startsBlank := isIn(s.peek(0), " \t")
		n := 0
		for !isIn(s.peek(n), yamlEnd) {
			n++
		}
		text.WriteString(s.take(n))
		lineBreak = s.lineBreak()
		breaks, end = s.blockBreaks(indent)
		if s.pos.column != indent || s.peek(0) == 0 {
			break
		}
		if folded && lineBreak == "\n" && !startsBlank && !isIn(s.peek(0), " \t") {
			if len(breaks) == 0 {
				text.WriteString(" ")
			}
		} else {
			text.WriteString(lineBreak)
		}
	}
	if chomp != '-' {
		text.WriteString(lineBreak)
	}
	if chomp == '+' {
		text.WriteString(strings.Join(breaks, ""))
	}
	return token{kind: tokScalar, start: start, end: end, value: text.String()}
}

func (s *scanner) blockBreaks(indent int) (breaks []string, end mark) {
	skip := func() {
		for s.pos.column < indent && s.peek(0) == ' ' {
			s.forward(1)
		}
	}
	end = s.pos
	skip()
	for isIn(s.peek(0), yamlBreaks) {
		breaks = append(breaks, s.lineBreak())
		end = s.pos
		skip()
	}
	return breaks, end
}

func (s *scanner) scanQuoted(quote rune) token {
	start := s.pos
	var text strings.Builder
	s.forward(1)
	s.quotedText(&text, quote == '"', start)
	for s.peek(0) != quote {
		s.quotedSpaces(&text, start)
		s.quotedText(&text, quote == '"', start)
	}
	s.forward(1)
	return token{kind: tokScalar, start: start, end: s.pos, value: text.String()}
}

func (s *scanner) quotedText(text *strings.Builder, double bool, start mark) {
	const context = "while scanning a double-quoted scalar"
	for {
		n := 0
		for !isIn(s.peek(n), `'"\`+yamlEndOrBlank) {
			n++
		}
		text.WriteString(s.take(n))
		ch := s.peek(0)
		switch {
		case !double && ch == '\'' && s.peek(1) == '\'':
			text.WriteByte('\'')
			s.forward(2)
		case double && ch == '\'' || !double && isIn(ch, `"\`):
			text.WriteRune(ch)
			s.forward(1)
		case double && ch == '\\':
			s.forward(1)
			ch = s.peek(0)
			if plain, ok := yamlEscape(ch); ok {
				text.WriteRune(plain)
				s.forward(1)
				continue
			}
			digits := map[rune]int{'x': 2, 'u': 4, 'U': 8}[ch]
			switch {
			case digits > 0:
				s.forward(1)
				for k := range digits {
					if !isHexRune(s.peek(k)) {
						s.fail(context, &start, "expected escape sequence of %d hexadecimal numbers, but found %s", digits, s.found(k))
					}
				}
				code := hexValue(s.prefix(digits))
				if code > utf8.MaxRune || code >= 0xd800 && code < 0xe000 {
					at := s.pos
					unsupportedYAML(at, "the escape for character %#x, which is not a Unicode character", code)
				}
				text.WriteRune(rune(code))
				s.forward(digits)
			case isIn(ch, yamlBreaks):
				s.lineBreak()
				text.WriteString(strings.Join(s.quotedBreaks(start), ""))
			default:
				s.fail(context, &start, "found unknown escape character %s", quoted(string(ch)))
			}
		default:
			return
		}
	}
}

func yamlEscape(ch rune) (rune, bool) {
	from := []rune("0abt\tnvfre \"\\/N_LP")
	to := []rune("\x00\a\b\t\t\n\v\f\r\x1b \"\\/\u0085\u00a0\u2028\u2029")
	for i, r := range from {
		if r == ch {
			return to[i], true
		}
	}
	return 0, false
}

func (s *scanner) quotedSpaces(text *strings.Builder, start mark) {
	n := 0
	for isIn(s.peek(n), " \t") {
		n++
	}
	blanks := s.take(n)
	switch ch := s.peek(0); {
	case ch == 0:
		s.fail("while scanning a quoted scalar", &start, "found unexpected end of stream")
	case isIn(ch, yamlBreaks):
		text.WriteString(foldBreak(s.lineBreak(), s.quotedBreaks(start)))
	default:
		text.WriteString(blanks)
	}
}

// foldBreak is what a line break and the empty lines after it stand for: a
// single "\n" is a space, and in front of others nothing.
func foldBreak(first string, rest []string) string {
	text := strings.Join(rest, "")
	if first != "\n" {
		return first + text
	}
	if len(rest) == 0 {
		return " "
	}
	return text
}

func (s *scanner) quotedBreaks(start mark) (breaks []string) {
	for {
		if s.atDocumentMarker("---") || s.atDocumentMarker("...") {
			s.fail("while scanning a quoted scalar", &start, "found unexpected document separator")
		}
		for isIn(s.peek(0), " \t") {
			s.forward(1)
		}
		if !isIn(s.peek(0), yamlBreaks) {
			return breaks
		}
		breaks = append(breaks, s.lineBreak())
	}
}

func (s *scanner) scanPlain() token {
	var text strings.Builder
	start := s.pos
	end := start
	indent := s.indent + 1
	afterColon := yamlEndOrBlank
	if s.flowLevel != 0 {
		afterColon += ",[]{}"
	}
	spaces := ""
	for s.peek(0) != '#' {
		n := 0
		for {
			ch := s.peek(n)
			if isIn(ch, yamlEndOrBlank) || ch == ':' && isIn(s.peek(n+1), afterColon) ||
				s.flowLevel != 0 && isIn(ch, ",?[]{}") {
				break
			}
			n++
		}
		if n == 0 {
			break
		}
		s.allowKey = false
		text.WriteString(spaces)
		text.WriteString(s.take(n))
		end = s.pos
		spaces = s.plainSpaces()
		if spaces == "" || s.flowLevel == 0 && s.pos.column < indent {
			break
		}
	}
	return token{kind: tokScalar, start: start, end: end, value: text.String(), plain: true}
}

func (s *scanner) plainSpaces() string {
	n := 0
	for s.peek(n) == ' ' {
		n++
	}
	blanks := s.take(n)
	if !isIn(s.peek(0), yamlBreaks) {
		return blanks
	}
	first := s.lineBreak()
	s.allowKey = true
	if s.atDocumentMarker("---") || s.atDocumentMarker("...") {
		return ""
	}
	var rest []string
	for isIn(s.peek(0), " "+yamlBreaks) {
		if s.peek(0) == ' ' {
			s.forward(1)
			continue
		}
		rest = append(rest, s.lineBreak())
		if s.atDocumentMarker("---") || s.atDocumentMarker("...") {
			return ""
		}
	}
	return foldBreak(first, rest)
}
