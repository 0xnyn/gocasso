package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The facts of a page are signs on the resources in every format.
func TestMarks(t *testing.T) {
	t.Parallel()
	st, _ := compile(t, changes(), engine.DefaultOptions())
	page, _, err := engine.NewPage(t.Context(), st, engine.PageOptions{
		Changes: true, StateFile: "../../testdata/overlay/plans/mixed-state.json", Drift: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	draw := func(p *engine.Page, choice string) (map[string]string, engine.Result) {
		r, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"svg", "html"}, Page: p, Marks: choice})
		if err != nil {
			t.Fatal(err)
		}
		marks := map[string]string{}
		for _, b := range r.Scene.Boxes {
			if b.Mark.Text != "" {
				marks[b.Name] = b.Mark.Text
			}
		}
		if has := strings.Contains(string(r.Files["svg"]), `class="mark"`); has != (len(marks) > 0) {
			t.Errorf("%q: marks in the SVG %t, in the scene %v", choice, has, marks)
		}
		return marks, r
	}
	first, r := draw(page, "")
	changed, _ := draw(page, "changes")
	drifted, _ := draw(page, "drift")
	if len(first) == 0 || len(first) != len(changed) || len(drifted) == 0 {
		t.Errorf("first %v, changes %v, drift %v", first, changed, drifted)
	}
	for node, text := range drifted {
		if text != "≠" {
			t.Errorf("drift of %s is %q", node, text)
		}
	}
	if !strings.Contains(string(r.Files["html"]), "aws_sqs_queue.retired") {
		t.Error("the page does not list the deleted queue, which is not drawn")
	}
	for _, p := range []*engine.Page{page, nil} {
		if none, _ := draw(p, engine.NoMarks); len(none) > 0 {
			t.Errorf("none: %v", none)
		}
	}
	for _, choice := range []string{"cost", "x"} {
		if _, err := engine.Render(t.Context(), st, engine.RenderOptions{Page: page, Marks: choice}); err == nil {
			t.Errorf("%s: no error", choice)
		}
	}
}

func TestView(t *testing.T) {
	t.Parallel()
	in := engine.Input{Source: "../../testdata/golden/aws/wordpress/input.tfdata.json"}
	full, _ := compile(t, in, engine.DefaultOptions())
	before := graph.PyRepr(full.Graph.ToValue())
	opt := engine.DefaultOptions()
	opt.Simplified = true
	simplified, _ := compile(t, in, opt)
	var sizes []int
	for _, level := range engine.DetailLevels() {
		st, err := engine.View(full, level)
		if err != nil {
			t.Fatal(err)
		}
		if level == "standard" && graph.PyRepr(st.Graph.ToValue()) != graph.PyRepr(simplified.Graph.ToValue()) {
			t.Error("standard is not --simplified")
		}
		sizes = append(sizes, st.Graph.Len())
	}
	if !slices.IsSortedFunc(sizes, func(a, b int) int { return b - a }) || sizes[0] == sizes[2] {
		t.Errorf("nodes by level: %v", sizes)
	}
	if graph.PyRepr(full.Graph.ToValue()) != before {
		t.Error("the state given was changed")
	}
	if _, err := engine.View(full, "x"); err == nil {
		t.Error("an unknown level is accepted")
	}
}

// A message that two formats have is given once.
func TestWarningsAreGivenOnce(t *testing.T) {
	t.Parallel()
	file := writeFile(t, "g.tvg.json", `{"aws_sqs_queue.q": []}`)
	st, _ := compile(t, engine.Input{Source: file}, engine.DefaultOptions())
	var got []string
	_, err := engine.Render(t.Context(), st, engine.RenderOptions{
		Formats: []string{"png", "pdf"}, Title: "\U00010380\U00010381", Warn: func(m string) { got = append(got, m) }, // Ugaritic
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if len(got) == 0 || len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("warnings: %q", got)
	}
}
