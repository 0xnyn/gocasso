package layout_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/dot"
	"github.com/0xnyn/gocasso/internal/layout/layered"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

// zones is a network of n zones with two nodes each, chained from zone to zone.
func zones(n int) *scene.Scene {
	s := &scene.Scene{Provider: "aws"}
	add := func(b scene.Box) int {
		i := len(s.Boxes)
		b.ID, b.Name, b.Icon = fmt.Sprint("b", i), fmt.Sprint("x.", i), -1
		s.Boxes = append(s.Boxes, b)
		if b.Parent >= 0 {
			s.Boxes[b.Parent].Children = append(s.Boxes[b.Parent].Children, i)
		}
		return i
	}
	title := func(w float64) scene.Title {
		return scene.Title{Block: scene.Block{W: w, H: 40, Items: []scene.Item{scene.Panel{}}}, Inset: 10}
	}
	vpc := add(scene.Box{Kind: scene.Container, Class: "VPCgroup", Parent: -1, Pad: 30, Title: title(200)})
	last := -1
	for range n {
		zone := add(scene.Box{Kind: scene.Container, Class: "AvailabilityZone", Type: "aws_az", Parent: vpc, Pad: 30, Title: title(700)})
		for range 2 {
			i := add(scene.Box{Parent: zone, W: 120, H: 140, Body: scene.Rect{W: 120, H: 120}})
			if last >= 0 {
				s.Edges = append(s.Edges, scene.Edge{ID: fmt.Sprint("e", i), From: last, To: i, Width: 2})
			}
			last = i
		}
	}
	return s
}

// strict returns the engines that keep zones in rows and long chains in columns.
func strict() []layout.Engine {
	return append([]layout.Engine{layered.Engine{}}, elkEngine()...)
}

func engines(t *testing.T) []layout.Engine {
	t.Helper()
	list := append(strict(), graphvizEngine()...)
	if _, err := exec.LookPath("dot"); err == nil {
		list = append(list, dot.Engine{})
	} else {
		t.Log("dot is not installed")
	}
	return list
}

func TestEngines(t *testing.T) {
	t.Parallel()
	s := zones(3)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, e := range engines(t) {
		t.Run(e.Name(), func(t *testing.T) {
			t.Parallel()
			want, err := e.Layout(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			m := measure.Of(s, want)
			if m.Escapes+m.Overlaps > 0 {
				t.Errorf("%+v", m)
			}
			if (e.Name() == "elk" || e.Name() == "layered") && m.Stacked > 0 {
				t.Error("the zones are not in a row")
			}
			for i, b := range s.Boxes {
				if b.Kind == scene.Container && want.Boxes[i].W < b.Title.W {
					t.Errorf("container %d is narrower than its caption", i)
				}
			}
			// Many at a time, all the same.
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					g, err := e.Layout(t.Context(), s)
					if err != nil || fmt.Sprint(*g) != fmt.Sprint(*want) {
						t.Errorf("another result: %v", err)
					}
				})
			}
			wg.Wait()
		})
	}
}

func TestEnginesCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, e := range engines(t) {
		if _, err := e.Layout(ctx, zones(2)); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: error %v", e.Name(), err)
		}
	}
}

func TestDotMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := (dot.Engine{}).Layout(t.Context(), zones(2)); !errors.Is(err, dot.ErrNotFound) {
		t.Errorf("error %v", err)
	}
}

// go-graphviz can fail with a success code and all positions zero.
func TestReadNoticesSilentFailure(t *testing.T) {
	t.Parallel()
	s := zones(1)
	for name, data := range map[string]string{
		"empty page": `{"bb":"0,0,0,0","objects":[]}`, "no boxes": `{"bb":"0,0,10,10"}`, "not JSON": `x`,
		"nonsense": `{"bb":"0,0,10,10","objects":[{"name":"n99","pos":"1,1"},{"name":"n2","pos":"nan,1"}]}`,
	} {
		if _, err := dot.Read(s, []byte(data), "graphviz"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestUnranked(t *testing.T) {
	t.Parallel()
	chain := func(class string, names [3]string, back bool) *scene.Scene {
		s := &scene.Scene{}
		for i, n := range names {
			s.Boxes = append(s.Boxes,
				scene.Box{Kind: scene.Container, Class: class, Name: n, Parent: -1, Children: []int{2*i + 1}},
				scene.Box{Name: "n", Parent: 2 * i, W: 1, H: 1})
		}
		s.Edges = []scene.Edge{{From: 1, To: 3}, {From: 3, To: 5}}
		if back {
			s.Edges = append(s.Edges, scene.Edge{From: 5, To: 1})
		}
		return s
	}
	distinct, copies := [3]string{"s.a", "s.b", "s.c"}, [3]string{"s.a~1", "s.a~2", "s.a~3"}
	for name, tt := range map[string]struct {
		s     *scene.Scene
		tiers bool
		want  bool
	}{
		"zones":                      {chain("AvailabilityZone", distinct, false), true, true},
		"tiers of subnets":           {chain("SubnetGroup", distinct, false), true, false},
		"tiers not wanted":           {chain("SubnetGroup", distinct, false), false, true},
		"copies of one subnet":       {chain("SubnetGroup", copies, false), true, true},
		"subnets in both directions": {chain("SubnetGroup", distinct, true), true, true},
	} {
		for i, got := range layout.Unranked(tt.s, tt.tiers) {
			if got != tt.want {
				t.Errorf("%s: edge %d is left out: %t", name, i, got)
			}
		}
	}
}
