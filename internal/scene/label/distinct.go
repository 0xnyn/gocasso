package label

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The reference cuts a label at the end, where the name of the resource is, so
// that what is left can be the same for every resource of a type. This is the
// part of gocasso that does better: see [Labeler.Cards].

// ellipsis stands for what was left out.
const ellipsis = "…"

// cardLines is how many lines a shortened label may have on a card.
const cardLines = 3

// Card is the label of a node.
type Card struct {
	// Lines are the lines on the card.
	Lines []string
	// Full is the whole label on one line.
	Full string
	// Short is set if Lines leave something out. On a card with the icon beside
	// the label, they are then the type and the name.
	Short bool
}

// Cards returns the labels of the nodes in one container. A label that has room
// is that of [Labeler.Node]. Of one that has not, the type is shortened before the
// name, and both in the middle, where they matter least. If two different
// labels still look the same, they show the part in which they differ. wide says
// that the cards have the icon beside the label.
func (l *Labeler) Cards(nodes []string, wide bool) map[string]Card {
	cards := make(map[string]Card, len(nodes))
	for _, node := range nodes {
		cards[node] = l.card(node, wide)
	}
	same := map[string][]string{} // visible text to nodes
	var order []string
	for _, node := range nodes {
		text := strings.Join(cards[node].Lines, " ")
		if same[text] == nil {
			order = append(order, text)
		}
		if !slices.Contains(same[text], node) {
			same[text] = append(same[text], node)
		}
	}
	for _, text := range order {
		l.separate(same[text], cards, wide)
	}
	return cards
}

// parts is the whole label in two parts, the type and the name, either of
// which can be empty. The type ends in a space, or in the dot of an address.
func (l *Labeler) parts(node string) (typ, name string) {
	if custom, ok := l.custom(node); ok {
		return "", custom
	}
	switch l.opt.Mode {
	case AddressNames:
		i := strings.LastIndex(hclName.ReplaceAllString(node, "$1"), ".") + 1
		return node[:i], node[i:]
	case ResourceNames:
		typ, _ = l.prettyParts(node, false)
		return typ + " ", hcl(node)
	case PrettyNames:
	}
	typ, name = l.prettyParts(node, true)
	return typ + " ", name
}

func (l *Labeler) card(node string, wide bool) Card {
	lines := l.Node(node)
	typ, name := l.parts(node)
	full := typ + name
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	c := Card{Lines: lines, Full: strings.Join(strings.Fields(full), " ")}
	if squash(full) == squash(strings.Join(lines, "")) {
		return c
	}
	c.Short = true
	c.Lines = l.shorten(node, typ, name, wide)
	return c
}

// shorten fits a label on a card.
func (l *Labeler) shorten(node, typ, name string, wide bool) []string {
	limit := l.chars(provider(node))
	if wide { // one line each, and cards of the width that they need
		limit = limit * 3 / 2
		return append(elide(pieces(typ, limit), limit, 1), elide(pieces(name, limit), limit, 1)...)
	}
	t, n := pieces(typ, limit), pieces(name, limit)
	if len(t) == 0 {
		return elide(n, limit, cardLines)
	}
	names := elide(n, limit, cardLines-1)
	return append(elide(t, limit, cardLines-len(names)), names...)
}

// Lines break after pieces: words, and the parts of words that are too long for
// a line, such as addresses. A piece includes what separates it from the next.
var (
	wordOf = regexp.MustCompile(`[^ ]+ ?`)
	partOf = regexp.MustCompile(`[^ ._\-/\[\]"]*[ ._\-/\[\]"]+|[^ ._\-/\[\]"]+`)
)

func pieces(text string, limit int) []string {
	var out []string
	for _, w := range wordOf.FindAllString(strings.Join(strings.Fields(text), " "), -1) {
		if size(w) <= limit {
			out = append(out, w)
		} else {
			out = append(out, partOf.FindAllString(w, -1)...)
		}
	}
	return out
}

func glue(pieces []string) string { return strings.TrimSpace(strings.Join(pieces, "")) }

// gap is the ellipsis after a piece, or at the start.
func gap(after []string) string {
	if n := len(after); n > 0 && strings.HasSuffix(after[n-1], " ") {
		return ellipsis + " "
	}
	return ellipsis
}

// size counts the characters that a line needs.
func size(s string) int { return len([]rune(strings.TrimSpace(s))) }

// middle leaves out the middle of a word that is longer than a line. More of
// the end is kept than of the start.
func middle(word string, limit int) string {
	if size(word) <= limit {
		return word
	}
	r := []rune(strings.TrimSpace(word))
	head := (limit - 1) / 3
	return string(r[:head]) + ellipsis + string(r[len(r)-(limit-1-head):])
}

// elide breaks pieces into lines of at most limit characters. If that takes more
// than so many lines, pieces from the middle are left out.
func elide(words []string, limit, maxLines int) []string {
	if len(words) == 0 {
		return nil
	}
	fits := make([]string, len(words))
	for i, w := range words {
		fits[i] = middle(w, limit)
	}
	lines := wrapPieces(fits, limit)
	if len(lines) <= maxLines {
		return balance(lines)
	}
	last := len(words) - 1
	if maxLines == 1 {
		// The first and the last word, and as many as fit from the end, then from
		// the start.
		text := func(head, tail int) string {
			return strings.TrimSpace(strings.Join(words[:head], "") + gap(words[:head]) + strings.Join(words[tail:], ""))
		}
		head, tail := 1, last
		if size(text(head, tail)) > limit {
			return []string{middle(glue(words), limit)}
		}
		for tail-1 > head && size(text(head, tail-1)) <= limit {
			tail--
		}
		for head+1 < tail && size(text(head+1, tail)) <= limit {
			head++
		}
		return []string{text(head, tail)}
	}
	// The last line has the end, and those before it the start.
	tail := last
	for tail > 0 && size(strings.Join(fits[tail-1:], "")) <= limit {
		tail--
	}
	var start []string
	for head := tail; head > 0; head-- {
		start = wrapPieces(append(slices.Clone(fits[:head]), ellipsis), limit)
		if len(start) < maxLines {
			break
		}
		start = start[:maxLines-1]
	}
	return append(start, glue(fits[tail:]))
}

// wrapPieces puts as many pieces on a line as fit.
func wrapPieces(words []string, limit int) []string {
	var lines []string
	for _, w := range words {
		if n := len(lines); n > 0 && size(lines[n-1]+w) <= limit {
			lines[n-1] += w
		} else {
			lines = append(lines, w)
		}
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return lines
}

// balance leaves no short word alone on the last line, as fit does, unless that
// would leave one alone on the line before.
func balance(lines []string) []string {
	if n := len(lines); n > 1 && size(lines[n-1]) <= 4 {
		if i := strings.LastIndex(lines[n-2], " "); i > 4 {
			lines[n-1] = lines[n-2][i+1:] + " " + lines[n-1]
			lines[n-2] = lines[n-2][:i]
		}
	}
	return lines
}

// separate changes the labels of nodes that look the same but are not, so that
// they show where they differ.
func (l *Labeler) separate(nodes []string, cards map[string]Card, wide bool) {
	var fulls []string
	for _, n := range nodes {
		if full := cards[n].Full; !slices.Contains(fulls, full) {
			fulls = append(fulls, full)
		}
	}
	if len(fulls) < 2 {
		return
	}
	limit := l.chars(provider(nodes[0]))
	room := cardLines - 1
	if wide {
		limit, room = limit*3/2, 1
	}
	words := make([][]string, len(fulls))
	for i, f := range fulls {
		words[i] = pieces(f, limit)
	}
	before, after := shared(words)
	taken := map[string]bool{}
	lines := map[string][]string{}
	for i, full := range fulls {
		w := words[i]
		// One line of what is the same, and then the difference.
		head := elide(w[:before], limit, 1)
		rest := w[before : len(w)-after]
		if after > 0 { // some of the end, for the eye
			rest = w[before:]
			if len(wrapPieces(rest, limit)) > room {
				rest = slices.Clone(w[before : len(w)-after])
				rest = append(rest, gap(rest))
			}
		}
		if len(rest) == 0 {
			rest = []string{ellipsis}
		}
		out := append(slices.Clone(head), elide(rest, limit, room+1-len(head))...)
		if taken[strings.Join(out, " ")] {
			// What differs is in the middle of long words: a number tells them
			// apart at least.
			n := 2
			last := out[len(out)-1]
			for ; taken[strings.Join(out, " ")]; n++ {
				mark := " #" + strconv.Itoa(n)
				out[len(out)-1] = middle(last, limit-len(mark)) + mark
			}
		}
		taken[strings.Join(out, " ")] = true
		lines[full] = out
	}
	for _, n := range nodes {
		c := cards[n]
		c.Lines, c.Short = lines[c.Full], true
		cards[n] = c
	}
}

// shared counts the words that all lists have at the start, and at the end.
func shared(lists [][]string) (before, after int) {
	shortest := len(lists[0])
	for _, w := range lists {
		shortest = min(shortest, len(w))
	}
	all := func(at func(w []string) string) bool {
		return !slices.ContainsFunc(lists, func(w []string) bool { return at(w) != at(lists[0]) })
	}
	for before < shortest && all(func(w []string) string { return w[before] }) {
		before++
	}
	for after < shortest-before && all(func(w []string) string { return w[len(w)-1-after] }) {
		after++
	}
	return before, after
}
