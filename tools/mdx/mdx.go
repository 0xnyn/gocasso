package mdx

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Frontmatter returns the head of a page, with the blank line after it. The
// title is shown as the heading of the page, so the body has none of its own.
// An empty sidebarTitle or description is left out.
func Frontmatter(title, sidebarTitle, description string) string {
	var b strings.Builder
	b.WriteString("---\ntitle: " + quote(title) + "\n")
	if sidebarTitle != "" && sidebarTitle != title {
		b.WriteString("sidebarTitle: " + quote(sidebarTitle) + "\n")
	}
	if description != "" {
		b.WriteString("description: " + quote(description) + "\n")
	}
	b.WriteString("---\n\n")
	return b.String()
}

// quote writes a string as YAML reads it, in the form of JSON.
func quote(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s) // a string cannot fail
	return strings.TrimSuffix(b.String(), "\n")
}

// Comment returns a line that neither Mintlify nor GitHub shows: a link
// reference definition that nothing refers to. It has no newline. A blank line
// must come before it, or it is shown as part of the paragraph above.
func Comment(text string) string {
	return "[//]: # (" + strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(text) + ")"
}

// flag matches a long option, with its value if one is attached.
var flag = regexp.MustCompile("^--[A-Za-z][\\pL\\pN_-]*(?:=[^\\s,;:()\\[\\]`|]*[^\\s,;:.()\\[\\]`|])?")

// Prose makes Markdown that has no code blocks safe for a page. Code spans and
// escapes stay as they are. Elsewhere braces, "<" and a lone "~" are escaped,
// "<br>" gets the form of JSX, and long options are put into code spans,
// because Mintlify's typography turns "--" into a dash. The destinations of
// links are left alone.
func Prose(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			b.WriteString(s[i : i+2])
			i += 2
		case c == '`':
			end := codeSpan(s, i)
			b.WriteString(s[i:end])
			i = end
		case strings.HasPrefix(s[i:], "]("):
			end := destination(s, i+2)
			b.WriteString(s[i:end])
			i = end
		case strings.HasPrefix(s[i:], "<br>"):
			b.WriteString("<br />")
			i += len("<br>")
		case strings.HasPrefix(s[i:], "<br />"):
			b.WriteString("<br />")
			i += len("<br />")
		case c == '{' || c == '}' || c == '<':
			b.WriteByte('\\')
			b.WriteByte(c)
			i++
		case c == '~' && !strings.HasPrefix(s[i+1:], "~") && (i == 0 || s[i-1] != '~'):
			b.WriteString(`\~`)
			i++
		case c == '-' && startsOption(s, i) && flag.MatchString(s[i:]):
			m := flag.FindString(s[i:])
			b.WriteString("`" + m + "`")
			i += len(m)
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// startsOption reports whether nothing before s[i] makes it part of a word or
// of a longer run of dashes.
func startsOption(s string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return r != '-' && !unicode.IsLetter(r) && !unicode.IsNumber(r)
}

// codeSpan returns the end of the code span that starts at s[i], or of the run
// of backticks there if it starts none. A span does not cross a blank line.
func codeSpan(s string, i int) int {
	n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
	stop := len(s)
	if k := strings.Index(s[i:], "\n\n"); k >= 0 {
		stop = i + k
	}
	for j := i + n; j < stop; {
		if s[j] != '`' {
			j++
			continue
		}
		m := len(s[j:stop]) - len(strings.TrimLeft(s[j:stop], "`"))
		if m == n {
			return j + m
		}
		j += m
	}
	return i + n
}

// destination returns the end of the destination of a link that starts at s[i].
func destination(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		case ' ', '\n':
			return i
		}
	}
	return i
}
