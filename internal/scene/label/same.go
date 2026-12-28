package label

import (
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Labels leave out what a reader rarely needs, such as the module, so two
// resources in different places of the code can have the same one. Then they show
// the part of their addresses that tells them apart: the certificates of module.acm
// and module.acm_alb are "ACM Certificate (acm)" and "ACM Certificate (acm_alb)".

// origin is an address in parts.
type origin struct {
	modules        []string // the innermost first
	typ, name, key string
	index, number  string // of a copy, as they are shown: [0] and #1
	resource       string // the address without these
}

func originOf(node string) origin {
	address, number, _ := strings.Cut(node, "~")
	o := origin{resource: address}
	parts := graph.AddressParts(address)
	for len(parts) > 2 && parts[0] == "module" {
		o.modules = append(o.modules, strings.ReplaceAll(parts[1], `"`, ""))
		parts = parts[2:]
	}
	slices.Reverse(o.modules)
	if len(parts) < 2 {
		return o
	}
	o.typ = parts[len(parts)-2]
	var key string
	o.name, key, _ = strings.Cut(parts[len(parts)-1], "[")
	o.key = strings.Trim(strings.ReplaceAll(key, `"`, ""), "[]")
	if _, err := strconv.Atoi(o.key); err == nil { // the number of a copy, not a name
		o.index, o.key = "["+o.key+"]", ""
		o.resource = strings.TrimSuffix(address, "["+key)
	}
	if number != "" {
		o.number = "#" + number
	}
	return o
}

// Distinguish changes the cards of all nodes of a diagram so that no two that look
// the same are for different resources. Copies of one resource differ only if they
// are in the same container, given by its number; in different ones, the containers
// tell them apart. A label that the user chose stays as it is.
func (l *Labeler) Distinguish(cards map[string]Card, container map[string]int, wide bool) {
	alike := func() [][]string {
		byText := map[string][]string{}
		for node, c := range cards {
			text := strings.TrimSpace(strings.Join(c.Lines, " "))
			if _, custom := l.custom(node); text != "" && !custom {
				byText[text] = append(byText[text], node)
			}
		}
		var groups [][]string
		for _, nodes := range byText {
			if slices.Sort(nodes); len(nodes) > 1 {
				groups = append(groups, nodes)
			}
		}
		slices.SortFunc(groups, slices.Compare)
		return groups
	}
	for _, nodes := range alike() {
		l.separate(nodes, cards, wide)
	}
	for _, nodes := range alike() {
		for node, words := range tellApart(nodes, container) {
			cards[node] = l.qualify(node, cards[node], words, wide)
		}
	}
	// What is too long for a card may have been shortened to the same.
	for _, nodes := range alike() {
		if words := tellApart(nodes, container); len(words) > 0 {
			for i, node := range nodes {
				if words[node] != "" {
					cards[node] = l.qualify(node, cards[node], "#"+strconv.Itoa(i+1), wide)
				}
			}
		}
	}
}

// tellApart returns the shortest part of the address that is different for each of
// some nodes, for those that need one.
func tellApart(nodes []string, container map[string]int) map[string]string {
	origins := make([]origin, len(nodes))
	var resources []origin // one for each
	deepest := 0
	for i, node := range nodes {
		o := originOf(node)
		origins[i] = o
		deepest = max(deepest, len(o.modules))
		if !slices.ContainsFunc(resources, func(x origin) bool { return x.resource == o.resource }) {
			resources = append(resources, o)
		}
	}
	var parts []func(origin) string
	for depth := range deepest {
		parts = append(parts, func(o origin) string {
			if depth < len(o.modules) {
				return o.modules[depth]
			}
			return ""
		})
	}
	parts = append(parts, func(o origin) string { return o.name }, func(o origin) string { return o.key },
		func(o origin) string {
			_, short, _ := strings.Cut(strings.TrimPrefix(o.typ, "tv_"), "_")
			return short
		},
		func(o origin) string { return strings.Join(append(slices.Clone(o.modules), o.name, o.key), " ") },
		func(o origin) string { return o.resource })
	part := func(origin) string { return "" }
	if len(resources) > 1 {
		for _, p := range parts {
			seen := map[string]bool{}
			for _, o := range resources {
				seen[p(o)] = true
			}
			if len(seen) == len(resources) {
				part = p
				break
			}
		}
	}
	words := map[string]string{}
	for i, node := range nodes {
		o := origins[i]
		text := part(o)
		beside, unclear := false, false // other copies in this container, and with the same number
		for k, other := range nodes {
			if k != i && origins[k].resource == o.resource && container[other] == container[node] {
				beside, unclear = true, unclear || origins[k].number == o.number
			}
		}
		switch {
		case !beside:
		case unclear:
			text = strings.TrimSpace(text + " " + o.index + o.number)
		default:
			text = strings.TrimSpace(text + " " + o.number)
		}
		if text != "" {
			words[node] = text
		}
	}
	return words
}

// qualify adds words to a card, on a line of their own; if there is none left, the
// label gets shorter.
func (l *Labeler) qualify(node string, c Card, words string, wide bool) Card {
	limit := l.chars(provider(node))
	if wide {
		limit = limit * 3 / 2
	}
	extra := "(" + middle(words, limit-2) + ")"
	c.Full = strings.TrimSpace(c.Full + " (" + words + ")")
	c.Lines = slices.Clone(c.Lines)
	if wide { // one line for the type, and one for the rest
		typ, name := l.parts(node)
		if !c.Short {
			c.Lines = append(elide(pieces(typ, limit), limit, 1), elide(pieces(name, limit), limit, 1)...)
		}
		c.Short = true
		if len(c.Lines) > 1 && size(c.Lines[1]+" "+extra) <= limit {
			c.Lines[1] += " " + extra
			return c
		}
		if len(c.Lines) > 1 {
			room := max(8, limit-size(extra)-1)
			c.Lines[1] = strings.Join(elide(pieces(c.Lines[1], room), room, 1), "") + " " + extra
			return c
		}
		c.Lines = append(c.Lines, extra)
		return c
	}
	if len(c.Lines) >= cardLines {
		c.Lines = elide(pieces(strings.Join(c.Lines, " "), limit), limit, cardLines-1)
		c.Short = true
	}
	c.Lines = append(c.Lines, extra)
	return c
}
