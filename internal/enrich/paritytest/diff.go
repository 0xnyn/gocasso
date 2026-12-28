package paritytest

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Diff is what differs between two states.
type Diff struct {
	// Content lists the differences that count, one a line.
	Content []string
	// Order names the keys whose content is equal but in another order: of
	// nodes or links in a graph, or of keys in a dict.
	Order []string
}

// Equal reports whether the content is equal.
func (d Diff) Equal() bool { return len(d.Content) == 0 }

// maxLines is how many differences are shown of one key.
const maxLines = 12

// String returns the differences as indented lines, shortened per key.
func (d Diff) String() string {
	var b strings.Builder
	shown := map[string]int{}
	for _, line := range d.Content {
		key, _, _ := strings.Cut(line, ":")
		if shown[key]++; shown[key] <= maxLines {
			b.WriteString("    " + line + "\n")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(shown)) {
		if more := shown[key] - maxLines; more > 0 {
			fmt.Fprintf(&b, "    %s: ... and %d more\n", key, more)
		}
	}
	return b.String()
}

// isGraph names the keys whose lists are links, which compare as multisets: in
// 14 golden cases their order comes from Python's hash seed. With three other
// seeds in all 41 cases, no list under any other key changed.
func isGraph(key string) bool {
	switch key {
	case "graphdict", "original_graphdict", "original_graphdict_with_relations":
		return true
	default:
		return false
	}
}

// compareStates compares two tfdata dicts key by key.
func compareStates(got, want *graph.Dict) Diff {
	var d Diff
	for key, w := range want.All() {
		g, ok := got.Lookup(key)
		switch {
		case !ok:
			d.add(key, "missing")
		case isGraph(key):
			d.graph(key, g, w)
		default:
			d.value(key, g, w)
		}
	}
	for key := range got.All() {
		if !want.Has(key) {
			d.add(key, "should not exist")
		}
	}
	return d
}

func (d *Diff) add(key, format string, args ...any) {
	// The path is empty for a difference at the top of a value.
	text := strings.TrimPrefix(fmt.Sprintf(format, args...), " ")
	d.Content = append(d.Content, key+": "+text)
}

func (d *Diff) graph(key string, got, want graph.Value) {
	g, err := graph.FromValue(got)
	if err != nil {
		d.add(key, "%v", err)
		return
	}
	w, err := graph.FromValue(want)
	if err != nil {
		d.add(key, "in the golden file: %v", err)
		return
	}
	before := len(d.Content)
	for node, links := range w.All() {
		have, ok := g.Lookup(node)
		if !ok {
			d.add(key, "node missing: %s -> %v", node, links.Slice())
			continue
		}
		missing, extra := multisetDiff(have.Slice(), links.Slice())
		var parts []string
		if len(missing) > 0 {
			parts = append(parts, fmt.Sprintf("links missing %v", missing))
		}
		if len(extra) > 0 {
			parts = append(parts, fmt.Sprintf("links extra %v", extra))
		}
		if len(parts) > 0 {
			d.add(key, "%s: %s", node, strings.Join(parts, ", "))
		}
	}
	for node, links := range g.All() {
		if !w.Has(node) {
			d.add(key, "node extra: %s -> %v", node, links.Slice())
		}
	}
	if len(d.Content) == before && !sameOrder(g, w) {
		d.Order = append(d.Order, key)
	}
}

func sameOrder(a, b *graph.Graph) bool {
	if !slices.Equal(a.Keys(), b.Keys()) {
		return false
	}
	for node, links := range a.All() {
		if !slices.Equal(links.Slice(), b.Get(node).Slice()) {
			return false
		}
	}
	return true
}

// multisetDiff returns what got lacks and what it has too much, sorted.
func multisetDiff(got, want []string) (missing, extra []string) {
	count := map[string]int{}
	for _, s := range want {
		count[s]++
	}
	for _, s := range got {
		count[s]--
	}
	for _, s := range slices.Sorted(maps.Keys(count)) {
		for n := count[s]; n > 0; n-- {
			missing = append(missing, s)
		}
		for n := count[s]; n < 0; n++ {
			extra = append(extra, s)
		}
	}
	return missing, extra
}

func (d *Diff) value(key string, got, want graph.Value) {
	before, sameOrder := len(d.Content), true
	d.walk(key, "", got, want, &sameOrder)
	if len(d.Content) == before && !sameOrder {
		d.Order = append(d.Order, key)
	}
}

// walk compares values strictly: 1, 1.0 and True are all different, since their
// str() is.
func (d *Diff) walk(key, at string, got, want graph.Value, sameOrder *bool) {
	switch w := want.(type) {
	case *graph.Dict:
		g, ok := got.(*graph.Dict)
		if !ok {
			d.differ(key, at, got, want)
			return
		}
		for k, x := range w.All() {
			y, ok := g.Lookup(k)
			if !ok {
				d.add(key, "%s missing, want %s", at+"["+quote(k)+"]", brief(x))
				continue
			}
			d.walk(key, at+"["+quote(k)+"]", y, x, sameOrder)
		}
		for k, y := range g.All() {
			if !w.Has(k) {
				d.add(key, "%s extra, is %s", at+"["+quote(k)+"]", brief(y))
			}
		}
		if *sameOrder && !slices.Equal(g.Keys(), w.Keys()) {
			*sameOrder = false
		}
	case *graph.List:
		g, ok := got.(*graph.List)
		if !ok || len(g.Items) != len(w.Items) {
			d.differ(key, at, got, want)
			return
		}
		for i, x := range w.Items {
			d.walk(key, fmt.Sprintf("%s[%d]", at, i), g.Items[i], x, sameOrder)
		}
	case *graph.Set:
		g, ok := got.(*graph.Set)
		if !ok {
			d.differ(key, at, got, want)
			return
		}
		missing, extra := multisetDiff(setTexts(g), setTexts(w))
		for _, x := range missing {
			d.add(key, "%s item missing: %s", at, x)
		}
		for _, x := range extra {
			d.add(key, "%s item extra: %s", at, x)
		}
	default:
		if kind(got) != kind(want) || graph.PyRepr(got) != graph.PyRepr(want) {
			d.differ(key, at, got, want)
		}
	}
}

func setTexts(s *graph.Set) []string {
	var texts []string
	for _, v := range s.Items() {
		texts = append(texts, string(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true})))
	}
	return texts
}

func (d *Diff) differ(key, at string, got, want graph.Value) {
	d.add(key, "%s is %s, want %s", at, brief(got), brief(want))
}

func kind(v graph.Value) string { return fmt.Sprintf("%T", v) }

func quote(s string) string { return graph.PyRepr(graph.Str(s)) }

// brief is the repr of a value, cut in the middle if it is long.
func brief(v graph.Value) string {
	text := []rune(graph.PyRepr(v))
	if len(text) <= 160 {
		return string(text)
	}
	return string(text[:100]) + " ... " + string(text[len(text)-50:])
}
