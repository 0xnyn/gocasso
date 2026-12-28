package layout

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/scene"
)

// Content returns everything in a container, at any depth, and what kind of
// content that is. If two containers have the same kind, such as the zones of a
// network that differ only in their numbers and address ranges, the boxes at the
// same index correspond.
func Content(s *scene.Scene, box int) (boxes []int, kind string) {
	type part struct {
		boxes []int
		kind  string
	}
	var parts []part
	for _, c := range s.Boxes[box].Children {
		in, k := Content(s, c)
		b := &s.Boxes[c]
		parts = append(parts, part{append([]int{c}, in...), b.Type + " " + general(b.Label) + "(" + k + ")"})
	}
	slices.SortStableFunc(parts, func(a, b part) int { return cmp.Compare(a.kind, b.kind) })
	var kinds []string
	for _, p := range parts {
		boxes = append(boxes, p.boxes...)
		kinds = append(kinds, p.kind)
	}
	return boxes, strings.Join(kinds, ",")
}

// general is a label without what tells the copies of a resource apart: address
// ranges, numbers, and single letters.
func general(label string) string {
	words := strings.FieldsFunc(label, func(r rune) bool { return unicode.IsSpace(r) || r == '-' || r == '_' })
	return strings.Join(slices.DeleteFunc(words, func(w string) bool {
		return utf8.RuneCountInString(w) == 1 || strings.ContainsFunc(w, unicode.IsDigit)
	}), " ")
}
