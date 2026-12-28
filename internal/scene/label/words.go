package label

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// round1 is float(f"{v:.1f}"), the form in which the reference stores sizes.
func round1(v float64) float64 {
	r, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 1, 64), 64)
	if err != nil {
		return math.Round(v*10) / 10
	}
	return r
}

// pyTitle is str.title(): a letter is a capital unless it follows a letter.
func pyTitle(s string) string {
	var b strings.Builder
	cased := false
	for _, r := range s {
		if cased {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(unicode.ToTitle(r))
		}
		cased = unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
	}
	return b.String()
}

func isAlpha(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return s != ""
}

// wordKey is re.sub(r"[^\w]", "", w).lower().
func wordKey(w string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return -1
	}, w))
}

// formatRegion is _format_region: us-east-1 becomes "US East 1".
func formatRegion(name string) string {
	words := nonEmpty(regionSplit.Split(name, -1))
	for i, w := range words {
		if len([]rune(w)) == 2 && isAlpha(w) {
			words[i] = strings.ToUpper(w)
		} else {
			words[i] = pyTitle(w)
		}
	}
	return strings.Join(words, " ")
}

// zoneLabel is _format_az_label. A name without the prefix is one from a graph
// file.
func zoneLabel(instance string, n *names) string {
	var out []string
	for _, p := range nonEmpty(strings.Split(strings.TrimPrefix(instance, "availability_zone_"), "_")) {
		key := wordKey(p)
		if key == "" {
			continue
		}
		if n.acronyms[key] || len([]rune(key)) == 2 && isAlpha(key) {
			out = append(out, strings.ToUpper(key))
		} else if m := zoneLetter.FindStringSubmatch(p); m != nil {
			out = append(out, m[1]+strings.ToLower(m[2]))
		} else {
			out = append(out, pyTitle(p))
		}
	}
	return "Availability Zone " + strings.Join(out, " ")
}

// titleCase is _title_case_dedup: words in title case, except acronyms and
// product names. dedup drops a word that was there before.
func (l *Labeler) titleCase(text string, n *names, dedup bool) string {
	seen := map[string]bool{}
	var words []string
	for _, w := range strings.Split(text, " ") {
		key := wordKey(w)
		if key == "" {
			continue
		}
		out, ok := l.brands[key]
		if !ok {
			if out = pyTitle(w); n.acronyms[key] {
				out = strings.ToUpper(key)
			}
		}
		if low := strings.ToLower(out); !dedup || !seen[low] {
			seen[low] = true
			words = append(words, out)
		}
	}
	return strings.Join(words, " ")
}

// joinParts is _join_type_and_instance, before the two are joined: the type, and
// the words of the name that are not in it already. The first word of the type is
// kept where it ends the name, unless it is the type's last word too.
func joinParts(typ, instance string) (string, string) {
	types, words := strings.Fields(typ), strings.Fields(instance)
	if len(types) == 0 {
		return "", instance
	}
	lower := map[string]bool{}
	for _, w := range types {
		lower[strings.ToLower(w)] = true
	}
	service, head := strings.ToLower(types[0]), strings.ToLower(types[len(types)-1])
	adds := false
	var kept []string
	for i, w := range words {
		w := strings.ToLower(w)
		if !lower[w] {
			adds = true
		}
		if !lower[w] || w == service && w != head && i == len(words)-1 {
			kept = append(kept, words[i])
		}
	}
	if !adds {
		return typ, ""
	}
	return strings.Join(types, " "), strings.Join(kept, " ")
}

func cutRunes(s string, limit int, middle bool) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if middle {
		head := (limit - 3) / 2
		return string(r[:head]) + "..." + string(r[len(r)-(limit-3-head):])
	}
	return strings.TrimRightFunc(string(r[:limit-3]), unicode.IsSpace) + "..."
}

// fit is _fit_to_card: it wraps a label to the width of a card, and cuts what
// has no place on it: at the end, or in the middle of a word whose end tells
// siblings apart.
func (l *Labeler) fit(text string, maxLines int, provider string, middle bool) string {
	limit := l.chars(provider)
	size := func(s string) int { return len([]rune(s)) }
	var lines []string
	for _, w := range strings.Fields(text) {
		if n := len(lines); n > 0 && size(lines[n-1])+1+size(w) <= limit {
			lines[n-1] += " " + w
		} else {
			lines = append(lines, w)
		}
	}
	for i := range lines {
		lines[i] = cutRunes(lines[i], limit, middle)
	}
	// No short word alone on the last line.
	if n := len(lines); n > 1 && size(lines[n-1]) <= 4 {
		if i := strings.LastIndex(lines[n-2], " "); i >= 0 {
			lines[n-1] = lines[n-2][i+1:] + " " + lines[n-1]
			lines[n-2] = lines[n-2][:i]
		}
	}
	if len(lines) > maxLines {
		rest := strings.Join(lines[maxLines-1:], " ")
		lines = append(lines[:maxLines-1:maxLines-1], cutRunes(rest, limit, middle))
	}
	return strings.Join(lines, "\n")
}

// wrapAddress is _wrap_tf_name: a Terraform address broken at its dots. 0
// lines means as many as it takes. The end is what tells siblings apart, so
// that is what stays.
func (l *Labeler) wrapAddress(name string, maxLines int, provider string) string {
	limit := l.chars(provider)
	size := func(s string) int { return len([]rune(s)) }
	if size(name) <= limit {
		return name
	}
	var lines []string
	current := ""
	for _, p := range strings.Split(name, ".") {
		candidate := p
		if current != "" {
			candidate = current + "." + p
		}
		if size(candidate) > limit && current != "" {
			lines = append(lines, current+".")
			current = p
		} else {
			current = candidate
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	if maxLines > 0 && len(lines) > maxLines {
		rest := []rune(strings.Join(lines[maxLines-1:], ""))
		if len(rest) > limit-3 {
			rest = rest[len(rest)-(limit-3):]
		}
		lines = append(lines[:maxLines-1:maxLines-1], "..."+string(rest))
	}
	for i, line := range lines {
		if r := []rune(line); len(r) > limit {
			lines[i] = string(r[:limit-3]) + "..."
		}
	}
	return strings.Join(lines, "\n")
}

// softBreak is _soft_break: a line break at the first space past softAt.
func softBreak(s string, softAt, maxLen int) string {
	r := []rune(s)
	clip := func(r []rune, n int) string { return string(r[:min(n, len(r))]) }
	if len(r) <= softAt {
		return clip(r, maxLen)
	}
	at := -1
	for i := softAt; i < len(r); i++ {
		if r[i] == ' ' {
			at = i
			break
		}
	}
	if at < 0 || at > maxLen {
		at = -1
		for i := softAt - 1; i >= 0; i-- {
			if r[i] == ' ' {
				at = i
				break
			}
		}
		if at < 0 {
			return clip(r, maxLen)
		}
	}
	keep := maxLen
	if at < maxLen {
		keep--
	}
	return string(r[:at]) + "\n" + clip(r[at+1:], keep)
}
