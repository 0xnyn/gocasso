package raster

import (
	"cmp"
	"image"
	"image/color"
	"slices"
)

// reduce picks 256 colours for a picture. The colours of a diagram are few and
// flat, so the most frequent ones are kept and others become the nearest of
// them; dithering would leave dots in the pale backgrounds.
func reduce(m *image.RGBA) *image.Paletted {
	const side = 32 // steps of each channel
	// A cell stands for colours that are nearly the same, and is shown as the one
	// that most of its pixels have, if there is one: votes go up for each pixel
	// with r, g, b and down for others.
	type cell struct{ index, n, votes, r, g, b int }
	cells := make([]cell, side*side*side)
	at := func(p []uint8) int { return int(p[0])>>3*side*side + int(p[1])>>3*side + int(p[2])>>3 }
	for i := 0; i+3 < len(m.Pix); i += 4 {
		p := m.Pix[i : i+3 : i+3]
		c := &cells[at(p)]
		r, g, b := int(p[0]), int(p[1]), int(p[2])
		c.n++
		switch {
		case c.votes == 0:
			c.votes, c.r, c.g, c.b = 1, r, g, b
		case c.r == r && c.g == g && c.b == b:
			c.votes++
		default:
			c.votes--
		}
	}
	var used []cell
	for i, c := range cells {
		if c.n > 0 {
			c.index = i
			used = append(used, c)
		}
	}
	slices.SortFunc(used, func(a, b cell) int { return cmp.Or(b.n-a.n, a.index-b.index) })
	kept := used[:min(256, len(used))]
	var palette color.Palette
	for _, c := range kept {
		palette = append(palette, color.RGBA{uint8(c.r), uint8(c.g), uint8(c.b), 0xFF}) //nolint:gosec // they were bytes
	}
	nearest := make([]uint8, len(cells))
	for _, c := range used {
		best := -1
		for i, k := range kept {
			d := (c.r-k.r)*(c.r-k.r) + (c.g-k.g)*(c.g-k.g) + (c.b-k.b)*(c.b-k.b)
			if best < 0 || d < best {
				best, nearest[c.index] = d, uint8(i)
			}
		}
	}
	out := image.NewPaletted(m.Bounds(), palette)
	for i := range out.Pix {
		out.Pix[i] = nearest[at(m.Pix[4*i:])]
	}
	return out
}
