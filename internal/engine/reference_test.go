package engine_test

import (
	"fmt"
	"html"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/scene"
)

func TestReferenceDrawing(t *testing.T) {
	t.Parallel()
	env := []string{"GOCASSO_COMPAT= TerraVision "}
	for _, c := range []struct {
		env    []string
		compat string
		want   bool
	}{
		{nil, "", false},
		{nil, "default", false},
		{nil, "terravision", true},
		{env, "", true},
		{env, "default", false},
		{[]string{"GOCASSO_COMPAT=default"}, "terravision", true},
	} {
		if got := engine.ReferenceDrawing(c.env, c.compat); got != c.want {
			t.Errorf("%q %q: %t", c.env, c.compat, got)
		}
	}
}

// drawnAs returns the text on each node's card, and the arrows between nodes.
func drawnAs(t *testing.T, st *enrich.State, reference bool) (cards map[string]string, arrows []string) {
	t.Helper()
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{Reference: reference})
	if err != nil {
		t.Fatal(err)
	}
	cards = map[string]string{}
	for _, b := range r.Scene.Boxes {
		if b.Kind == scene.Node {
			cards[b.Name] = strings.Join(b.Lines, "\n")
		}
	}
	for _, e := range r.Scene.Edges {
		arrows = append(arrows, fmt.Sprintf("%s -> %s both=%t dashed=%t", r.Scene.Boxes[e.From].Name, r.Scene.Boxes[e.To].Name, e.Both, e.Dashed))
	}
	slices.Sort(arrows)
	return cards, arrows
}

// With --compat terravision, code is drawn as TerraVision's own recorded drawing
// has it: the same nodes, text on their cards, and arrows. By default, the same
// graph has the same nodes and arrows, and other text only where TerraVision cuts
// it.
func TestCompatDrawsAsTheReference(t *testing.T) {
	t.Parallel()
	drawings, err := enginetest.Reference()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"aws/firehose-lambda", "azure/azure-aks"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := drawings["golden/"+name]
			in := engine.Input{Source: filepath.Join("..", "..", "testdata", "golden", filepath.FromSlash(name), "input.tfdata.json")}
			st, _ := compile(t, in, compat())
			cards, arrows := drawnAs(t, st, true)
			if len(cards) != len(want.Nodes) || len(cards) == 0 {
				t.Errorf("%d nodes, want %d", len(cards), len(want.Nodes))
			}
			for _, n := range want.Nodes {
				text, _ := want.Labels[n.Name][1].(string)
				if got, ok := cards[n.Name]; !ok || got != html.UnescapeString(text) {
					t.Errorf("%s has the text %q, want %q", n.Name, got, text)
				}
			}
			var recorded []string
			for _, a := range want.Arrows {
				if a.Kind == "" && a.Style != "invis" {
					recorded = append(recorded, fmt.Sprintf("%s -> %s both=%t dashed=%t", a.From, a.To, a.Dir == "both", a.Style == "dashed"))
				}
			}
			slices.Sort(recorded)
			if !slices.Equal(arrows, recorded) || len(arrows) == 0 {
				t.Errorf("arrows\n%q, want\n%q", arrows, recorded)
			}

			ours, same := drawnAs(t, st, false)
			if !slices.Equal(same, arrows) || len(ours) != len(cards) {
				t.Errorf("by default there are %d nodes and the arrows\n%q", len(ours), same)
			}
			changed := 0
			for node, text := range ours {
				if text == cards[node] {
					continue
				}
				changed++
				if !strings.HasSuffix(cards[node], "...") {
					t.Errorf("%s: %q became %q, though it was not cut", node, cards[node], text)
				}
			}
			if changed == 0 {
				t.Error("no label is another; the case shows nothing")
			}
		})
	}
}

// No recorded case has an arrow that KW-56 is about: from a shared service to a
// type that always has its arrows.
func TestCompatLeavesOutSharedServiceArrows(t *testing.T) {
	t.Parallel()
	in := engine.Input{Source: writeFile(t, "g.tvg.json", `{"aws_acm_certificate.cert": ["aws_lb.web"], "aws_lb.web": ["aws_eip.ip"]}`)}
	st, _ := compile(t, in, compat())
	const always, shared = "aws_lb.web -> aws_eip.ip both=false dashed=false", "aws_acm_certificate.cert -> aws_lb.web both=false dashed=false"
	if _, got := drawnAs(t, st, true); !slices.Equal(got, []string{always}) {
		t.Errorf("compat: %q", got)
	}
	if _, got := drawnAs(t, st, false); !slices.Equal(got, []string{shared, always}) {
		t.Errorf("default: %q", got)
	}
}
