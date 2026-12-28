package ai

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

const (
	// contextLimit is the length of the context in characters.
	contextLimit = 8000
	// readmeLimit is how much of a README is read, in bytes. Far more than the
	// context can hold, so that the cut never shows.
	readmeLimit = 1 << 20

	noContext = "(no additional context available)"
	cutMark   = "\n... [cut]"
)

// section is one part of the context.
type section struct {
	text string
	// least is how many characters the section keeps, if it has them, when the
	// context is too long; rank says who gets first what the others leave.
	least, rank int
}

// contextBlock is _extract_context_block: what the project says about itself.
//
// Unless compat is set, it differs in two ways. Secrets are taken out by r. And
// a context over the limit is not cut at its end, where a long README leaves
// nothing of the comments: each section is cut on its own, see [fit]. A context
// within the limit is the same text as the reference's.
func contextBlock(st *enrich.State, sourceDir string, r *redact.Redactor, compat bool) string {
	if r != nil && r.Strict != nil {
		return noContext
	}
	hide := r.Text
	if compat {
		hide = func(s string) string { return s }
	}
	var sections []section
	if name, text := readme(sourceDir); text != "" {
		sections = append(sections, section{"### Project README (" + name + ")\n" + hide(text), 2000, 3})
	}

	if comments := st.Extras.GetDict("tf_comments"); comments.Len() > 0 {
		var lines []string
		for resource, comment := range comments.All() {
			if len(lines) == 200 {
				break
			}
			lines = append(lines, resource+": "+hide(graph.PyStr(comment)))
		}
		sections = append(sections, section{"### Resource Comments\n" + strings.Join(lines, "\n"), 3000, 1})
	}

	if comments := st.Extras.GetList("tf_unattached_comments"); comments != nil {
		var lines []string
		seen := map[string]bool{}
		for _, v := range comments.Items {
			line, _ := v.(graph.Str)
			if line != "" && !seen[string(line)] && len(lines) < 100 {
				seen[string(line)] = true
				lines = append(lines, hide(string(line)))
			}
		}
		if len(lines) > 0 {
			sections = append(sections, section{"### Project Comments\n" + strings.Join(lines, "\n"), 1500, 2})
		}
	}

	var lines []string
	for resource := range st.Meta.All() {
		tags := st.Meta.GetDict(resource).GetDict("tags")
		if tags.Len() == 0 || len(lines) == 200 {
			continue
		}
		if !compat {
			attrs := &graph.Dict{}
			attrs.Set("tags", tags) // below an attribute, so that keys are cleaned, too
			tags = r.Attributes(attrs).GetDict("tags")
		}
		var pairs []string
		for k, v := range tags.All() {
			pairs = append(pairs, k+"="+graph.PyStr(v))
		}
		lines = append(lines, resource+": "+strings.Join(pairs, " "))
	}
	if len(lines) > 0 {
		sections = append(sections, section{"### Resource Tags\n" + strings.Join(lines, "\n"), 1000, 4})
	}

	if len(sections) == 0 {
		return noContext
	}
	if !compat {
		fit(sections, contextLimit)
	}
	texts := make([]string, len(sections))
	for i, s := range sections {
		texts[i] = s.text
	}
	block := strings.Join(texts, "\n\n")
	if compat && utf8.RuneCountInString(block) > contextLimit {
		block = firstRunes(block, contextLimit) + "\n... [context truncated]"
	}
	return block
}

// fit shortens sections so that together, with the empty lines between them,
// they have at most limit characters. Each keeps its least; what is left over
// goes to the others by rank: comments on resources, other comments, the
// README, tags.
func fit(sections []section, limit int) {
	left := limit - 2*(len(sections)-1)
	total := 0
	share := make([]int, len(sections))
	for i, s := range sections {
		n := utf8.RuneCountInString(s.text)
		total += n
		share[i] = min(n, s.least)
	}
	if total <= left {
		return
	}
	for _, n := range share {
		left -= n
	}
	for rank := 1; rank <= 4; rank++ {
		for i, s := range sections {
			if s.rank == rank {
				more := min(left, utf8.RuneCountInString(s.text)-share[i])
				share[i] += more
				left -= more
			}
		}
	}
	for i := range sections {
		sections[i].text = cut(sections[i].text, share[i])
	}
}

// cut shortens s to n characters, a mark included, at the end of a line if one
// is near.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	s = firstRunes(s, n-len(cutMark))
	if i := strings.LastIndexByte(s, '\n'); i > len(s)*3/4 {
		s = s[:i]
	}
	return s + cutMark
}

func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// readme returns the first README in a folder that has any text. Unlike the
// reference it does not follow a link that leads out of the folder: the source
// may be anyone's, and what is read here is sent away.
func readme(dir string) (name, text string) {
	if dir == "" {
		return "", ""
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", ""
	}
	defer func() { _ = root.Close() }()
	for _, name := range []string{"README.md", "README.MD", "Readme.md", "README", "README.txt"} {
		if info, err := root.Stat(name); err != nil || !info.Mode().IsRegular() {
			continue
		}
		f, err := root.Open(name)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, readmeLimit))
		_ = f.Close()
		if err != nil {
			continue
		}
		if text := graph.PyStrip(pythonText(data)); text != "" {
			return name, text
		}
	}
	return "", ""
}

// pythonText is what Python's read_text(errors="replace") makes of a file: line
// ends become "\n", and each run of bytes that starts a character but does not
// finish it becomes one U+FFFD.
func pythonText(data []byte) string {
	var b strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size <= 1 {
			size = brokenRune(data)
		}
		b.WriteRune(r)
		data = data[size:]
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(b.String())
}

// brokenRune returns how many bytes at the start of data could have begun a
// character, at least one.
func brokenRune(data []byte) int {
	first, need, low, high := data[0], 0, byte(0x80), byte(0xBF)
	switch {
	case first >= 0xC2 && first <= 0xDF:
		need = 1
	case first >= 0xE0 && first <= 0xEF:
		need = 2
	case first >= 0xF0 && first <= 0xF4:
		need = 3
	}
	switch first {
	case 0xE0:
		low = 0xA0
	case 0xED:
		high = 0x9F
	case 0xF0:
		low = 0x90
	case 0xF4:
		high = 0x8F
	}
	n := 1
	for n <= need && n < len(data) && data[n] >= low && data[n] <= high {
		n++
		low, high = 0x80, 0xBF
	}
	return n
}
