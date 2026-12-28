package build_test

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/scene/build"
)

// TestPlanMatchesReference compares which boxes, nodes and arrows are drawn,
// and what is in what, with the reference's drawings.
func TestPlanMatchesReference(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.RecordedCases(true)
	if err != nil {
		t.Fatal(err)
	}
	drawings, err := enginetest.Reference()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		want := drawings[c.Name]
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			st, err := c.State()
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := build.PlanLines(st)
			if err != nil {
				t.Fatal(err)
			}
			var wanted []string
			for _, b := range want.Boxes {
				wanted = append(wanted, fmt.Sprintf("box %s in %s", b.Name, b.Parent))
			}
			for _, n := range want.Nodes {
				wanted = append(wanted, fmt.Sprintf("node %s in %s edge=%t", n.Name, n.Parent, n.Edge))
			}
			kinds := map[string]int{"": 0, "group": 1, "box": 2}
			for _, a := range want.Arrows {
				if a.Kind == "group" {
					a.Text = "peering"
				}
				wanted = append(wanted, fmt.Sprintf("arrow %s -> %s both=%t %s %d %q", a.From, a.To, a.Dir == "both", a.Style, kinds[a.Kind], a.Text))
			}
			if len(wanted) < 3 {
				t.Fatalf("the reference draws only %q", wanted)
			}
			t.Logf("%d boxes, nodes and arrows", len(wanted))
			if diff := difference(got, wanted); diff != "" {
				t.Errorf("(-reference +gocasso)\n%s", diff)
			}
		})
	}
}

// difference lists what is in one multiset and not in the other.
func difference(got, want []string) string {
	count := map[string]int{}
	for _, s := range got {
		count[s]++
	}
	for _, s := range want {
		count[s]--
	}
	var lines []string
	for s, n := range count {
		if n > 0 {
			lines = append(lines, "+ "+s)
		} else if n < 0 {
			lines = append(lines, "- "+s)
		}
	}
	slices.SortFunc(lines, func(a, b string) int { return cmp.Or(cmp.Compare(a[2:], b[2:]), cmp.Compare(a, b)) })
	return strings.Join(lines, "\n")
}
