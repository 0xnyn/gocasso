package scene_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/scene"
)

func TestSigns(t *testing.T) {
	t.Parallel()
	b := scene.Box{Items: []scene.Item{
		scene.Picture{R: scene.Rect{X: 40, Y: 40, W: 100, H: 100}},
		scene.Text{X: 90, Y: 170, W: 80, Size: 28, Anchor: scene.Center}, // the label
		scene.Disc{Center: scene.Point{X: 20, Y: 60}, R: 18},
		scene.Text{X: 20, Y: 66, W: 10, Size: 20, Anchor: scene.Center}, // the number
		scene.Picture{R: scene.Rect{X: 100, W: 30, H: 30}},
		scene.Text{X: 136, Y: 24, W: 50, Size: 20},
	}}
	want := []scene.Rect{{X: 2 + 5, Y: 42 + 7, W: 36, H: 36}, {X: 100 + 5, Y: 0 + 7, W: 86, H: 30}}
	if got := b.Signs(scene.Rect{X: 5, Y: 7, W: 200, H: 200}); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	b.Kind = scene.Container
	if b.Signs(scene.Rect{}) != nil {
		t.Error("a container has signs")
	}
}

func TestHeads(t *testing.T) {
	t.Parallel()
	e := scene.Edge{Width: 2.5, Both: true}
	got := e.Heads([]scene.Point{{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 200}})
	want := []scene.Rect{{X: 93.5, Y: 184, W: 13, H: 16}, {X: 0, Y: -6.5, W: 16, H: 13}}
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if e.Heads(nil) != nil {
		t.Error("no route has heads")
	}
}
