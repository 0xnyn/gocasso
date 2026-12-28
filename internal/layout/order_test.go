package layout_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

func TestByName(t *testing.T) {
	t.Parallel()
	s := &scene.Scene{}
	var row []int
	for i, name := range []string{"Zone 10", "Zone 2", "Zone 1c", "Zone 1a", "Zone 02", "Zone", "Zone 1a"} {
		s.Boxes = append(s.Boxes, scene.Box{Label: name, Class: "AvailabilityZone"})
		row = append(row, i)
	}
	if got, want := layout.ByName(s, row), []int{5, 3, 6, 2, 1, 4, 0}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

// Zones are in the order of their names, whatever the order in which they come
// and to which their lines pull them.
func TestZonesAreInOrder(t *testing.T) {
	t.Parallel()
	for _, e := range strict() {
		for _, names := range [][]string{{"1a", "1c", "1b"}, {"1c", "1b", "1a"}, {"1b", "1a", "1c"}} {
			s := zones(len(names))
			var row []int
			for i := range s.Boxes {
				if s.Boxes[i].Class == "AvailabilityZone" {
					s.Boxes[i].Label = "Availability Zone " + names[len(row)]
					row = append(row, i)
				}
			}
			g, err := e.Layout(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			if !layout.InOrder(s, g) {
				t.Errorf("%v: %v", names, []scene.Rect{g.Boxes[row[0]], g.Boxes[row[1]], g.Boxes[row[2]]})
			}
		}
	}
}
