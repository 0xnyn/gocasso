package svg_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/layered"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/render/svg"
	"github.com/0xnyn/gocasso/internal/scene"
)

// wild makes a scene from random numbers: deep nesting, odd sizes, texts that
// would break XML. If broken is set, it also violates the rules of a scene.
func wild(r *rand.Rand, broken bool) *scene.Scene {
	names := []string{"plain", `<script>"&'`, "a\x00b\x1f", "漢字", "--><x>", strings.Repeat("long ", 30), "\xff\xfe", ""}
	word := func() string { return names[r.IntN(len(names))] }
	block := func() scene.Block {
		if r.IntN(3) == 0 {
			return scene.Block{}
		}
		w, h := 1+300*r.Float64(), 1+60*r.Float64()
		return scene.Block{W: w, H: h, Items: []scene.Item{
			scene.Panel{R: scene.Rect{W: w, H: h}, Style: scene.Style{Fill: "#FFFFFF"}},
			scene.Text{X: 1, Y: h, S: word(), Size: 20, Color: "#000000", W: w},
			scene.Picture{R: scene.Rect{W: 10, H: 10}, Image: r.IntN(2)},
		}}
	}
	img := scene.Image{Path: "x.png", MediaType: "image/png", Width: 1, Height: 1, Data: []byte("x")}
	s := &scene.Scene{Provider: "aws", Images: []scene.Image{img, img}, Title: block(), Footer: block(), Legend: block()}
	parents := []int{-1}
	for i := range 2 + r.IntN(25) {
		p := parents[r.IntN(len(parents))]
		b := scene.Box{ID: "b" + strconv.Itoa(i), Name: word(), Label: word(), Parent: p, W: 1 + 300*r.Float64(), H: 1 + 300*r.Float64(), Icon: -1}
		if r.IntN(3) == 0 {
			b.Kind, b.Pad = scene.Container, 60*r.Float64()
			b.Class = []string{"AvailabilityZone", "SubnetGroup", "VPCgroup"}[r.IntN(3)]
			b.Title = scene.Title{Block: block(), Side: scene.Side(r.IntN(2)), Align: scene.Align(r.IntN(3)), Inset: 20 * r.Float64()}
			b.Badge = block()
			b.Style = scene.Style{Stroke: "#000000", Width: 2, Dashed: true}
			parents = append(parents, i)
		} else {
			b.Items = block().Items
		}
		b.Body = scene.Rect{W: b.W, H: b.H}
		s.Boxes = append(s.Boxes, b)
		if p >= 0 {
			s.Boxes[p].Children = append(s.Boxes[p].Children, i)
		}
	}
	for i := range r.IntN(40) {
		a, b := r.IntN(len(s.Boxes)), r.IntN(len(s.Boxes))
		if broken || !s.Within(a, b) && !s.Within(b, a) {
			s.Edges = append(s.Edges, scene.Edge{ID: "e" + strconv.Itoa(i), From: a, To: b, Kind: scene.EdgeKind(r.IntN(3)), Both: r.IntN(2) == 0, Dashed: r.IntN(2) == 0, Color: "#000000", Width: 2, Label: block(), Text: word()})
		}
	}
	if broken {
		switch b := &s.Boxes[r.IntN(len(s.Boxes))]; r.IntN(6) {
		case 0:
			b.Parent = len(s.Boxes) + 3
		case 1:
			b.Children = append(b.Children, -5)
		case 2:
			b.W, b.H, b.Kind = -4, 0, scene.Node
		case 3:
			b.Items = append(b.Items, scene.Picture{Image: 99})
		case 4:
			s.Edges = append(s.Edges, scene.Edge{From: -1, To: 1000})
		case 5:
			s.Hints = append(s.Hints, scene.Hint{Before: 7000, After: 0})
		}
	}
	return s
}

// FuzzDraw lays out and draws wild scenes with the default engine.
func FuzzDraw(f *testing.F) {
	for seed := range uint64(60) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		if err := wild(rand.New(rand.NewPCG(seed, 2)), true).Validate(); err == nil { //nolint:gosec // a repeatable test
			t.Error("a broken scene passes")
		}
		s := wild(rand.New(rand.NewPCG(seed, 1)), false) //nolint:gosec // as above
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		engine := layered.Engine{}
		g, err := engine.Layout(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		if g, err = adjust.Finish(t.Context(), s, g); err != nil {
			t.Fatal(err)
		}
		if m := measure.Of(s, g); m.Escapes+m.Overlaps+m.Unrouted > 0 {
			t.Errorf("%s: %+v", engine.Name(), m)
		}
		var b bytes.Buffer
		if err := (svg.Renderer{Generator: "a -- b"}).Render(t.Context(), &b, s, g); err != nil {
			t.Fatal(err)
		}
		d := xml.NewDecoder(&b)
		scripts := 0
		for {
			token, err := d.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("not well-formed: %v", err)
			}
			if e, ok := token.(xml.StartElement); ok && e.Name.Local == "script" {
				scripts++
			}
		}
		if scripts > 0 {
			t.Error("text became an element")
		}
	})
}

func TestRejectsForeignGeometry(t *testing.T) {
	t.Parallel()
	s := wild(rand.New(rand.NewPCG(1, 1)), false) //nolint:gosec // a repeatable test
	if err := (svg.Renderer{}).Render(t.Context(), io.Discard, s, layout.New("x", s)); err == nil {
		t.Error("a geometry without positions is drawn")
	}
	if err := (svg.Renderer{}).Render(t.Context(), io.Discard, s, layout.New("x", &scene.Scene{})); err == nil {
		t.Error("the geometry of another scene is drawn")
	}
}
