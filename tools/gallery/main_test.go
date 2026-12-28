package main

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/layout/measure"
)

// In no picture of the default layout does a line turn on another one, where a
// reader could not tell which goes on where, or run on top of it.
func TestLinesAreDistinct(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(!testing.Short())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		st, err := c.State()
		if err != nil {
			t.Fatal(err)
		}
		r, err := engine.Render(t.Context(), st, engine.RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if m := measure.Of(r.Scene, r.Geometry); m.Touching+m.SharedBend+m.Overlaid > 0 {
			t.Errorf("%s: %d bends on another line, %d shared by two, %d pairs of lines on each other", c.Name, m.Touching, m.SharedBend, m.Overlaid)
		}
	}
}
