package text_test

import (
	"math"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/scene/text"
)

func TestWidth(t *testing.T) {
	t.Parallel()
	m, err := text.NewMeasurer()
	if err != nil {
		t.Fatal(err)
	}
	// Liberation Sans has the widths of Arial, in 1/2048 of the size.
	for s, want := range map[string]float64{
		"": 0, "H": 1479, "ii": 910, "0123": 4 * 1139, "漢字": 4096, "é": 1139, "\u0301": 0,
	} {
		if got := m.Width(s, 2048, false); math.Abs(got-want) > 1.5 {
			t.Errorf("%q is %g wide, want %g", s, got, want)
		}
	}
	const s = "Availability Zone"
	if r, b := m.Width(s, 28, false), m.Width(s, 28, true); b <= r {
		t.Errorf("bold is %g wide, regular %g", b, r)
	}
	if a, b := m.Width(s, 10, false), m.Width(s, 20, false); math.Abs(2*a-b) > 1e-9 {
		t.Errorf("the width does not scale: %g, %g", a, b)
	}
	if kerned := m.Width("AVAVAV", 2048, false); kerned >= 6*1366 {
		t.Errorf("%g: no kerning", kerned)
	}
	if f := strings.Join(m.Families(), ","); !strings.HasPrefix(f, "Liberation Sans,") {
		t.Errorf("families %s", f)
	}
}
