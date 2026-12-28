package html_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
)

// TestInferred draws what enrichment has made up with a dashed frame, a note and
// an entry in the legend, in every format. The files are what the correction of
// KW-07 changes in an export: a graph file has no attributes, so in the one
// after it made-up resources are missing, and in the one before nothing tells
// them from others. In a state they have a mark.
func TestInferred(t *testing.T) {
	t.Parallel()
	const dir = "../../../testdata/corrections/decisions/KW-07/"
	for name, want := range map[string]string{ // a resource that is made up
		"aws-eks-basic":          "aws_ecr_repository.ecr",
		"aws-sns-sqs-lambda":     "aws_cloudwatch_log_group.cloudwatch",
		"gcp-gcp-us1-compute":    "",
		"aws-eventbridge-lambda": "aws_cloudwatch_log_group.cloudwatch",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			load := func(suffix string) *enrich.State {
				st, err := engine.LoadGraph(filepath.Join(dir, name+suffix), engine.GraphOptions{})
				if err != nil {
					t.Fatal(err)
				}
				return st
			}
			after, st := load(".after.tvg.json"), load(".before.tvg.json")
			formats := []string{"svg", "drawio", "html", "pdf"}
			draw := func(st *enrich.State) engine.Result {
				r, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: formats})
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			for _, x := range []*enrich.State{after, st} {
				r := draw(x)
				for _, b := range r.Scene.Boxes {
					if b.Inferred {
						t.Errorf("%s is inferred in a graph file", b.Name)
					}
				}
				if !r.Scene.Legend.Empty() {
					t.Error("there is a legend")
				}
			}
			if st.Meta == nil {
				st.Meta = &graph.Dict{}
			}
			made := map[string]bool{}
			for node := range st.Graph.All() {
				if !after.Graph.Has(node) {
					made[node] = true
					flag := &graph.Dict{}
					flag.Set(enrich.InferredKey, graph.Bool(true))
					st.Meta.Set(node, flag)
				}
			}
			if want != "" && !made[want] {
				t.Fatalf("%s is not made up: %v", want, made)
			}
			r := draw(st)
			n, captions := 0, 0 // a caption is a group of its own in SVG
			for _, b := range r.Scene.Boxes {
				if b.Inferred != made[b.Name] {
					t.Errorf("%s: inferred %t, want %t", b.Name, b.Inferred, made[b.Name])
				}
				if b.Inferred {
					n++
					if b.Kind == scene.Container && !b.Title.Empty() {
						captions++
					}
					if !b.Style.Dashed || !b.Style.Visible() {
						t.Errorf("%s has the frame %+v", b.Name, b.Style)
					}
				}
			}
			if n == 0 {
				t.Fatal("nothing made up is drawn")
			}
			for format, marks := range map[string]string{
				"svg": "(inferred)</desc>", "drawio": `tooltip="` + scene.InferredNote, "html": `"inferred":"` + scene.InferredNote,
			} {
				want := n
				if format == "svg" {
					want += captions
				}
				if got := bytes.Count(r.Files[format], []byte(marks)); got != want {
					t.Errorf("%s has %d marks, want %d", format, got, want)
				}
			}
			if !strings.Contains(string(r.Files["svg"]), ">"+scene.InferredNote+"</text>") {
				t.Error("the legend does not explain it")
			}
		})
	}
}
