package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"

	"golang.org/x/image/draw"
)

// maxPreview is the size aimed at for the picture in a result. Claude replaces a
// result of more than about 150,000 characters by a pointer, and the in-chat
// view then gets nothing; 100 KB are 133,000 characters of base64.
const maxPreview = 100_000

// previewEdges returns the lengths of the longer side to try, in pixels. Models
// scale pictures of more than 1568 down.
func previewEdges() []int { return []int{1568, 1344, 1152, 960, 800, 640, 512} }

// preview makes a small PNG of a PNG: at most 256 colours, and as large as fits.
func preview(ctx context.Context, data []byte) ([]byte, error) {
	full, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the picture: %w", err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	size := full.Bounds().Size()
	long := max(size.X, size.Y, 1)
	for _, edge := range previewEdges() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		edge = min(edge, long)
		small := image.NewRGBA(image.Rect(0, 0, max(1, size.X*edge/long), max(1, size.Y*edge/long)))
		draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(small, small.Bounds(), full, full.Bounds(), draw.Over, nil)
		var b bytes.Buffer
		if err := encoder.Encode(&b, quantize(small)); err != nil {
			return nil, fmt.Errorf("write the picture: %w", err)
		}
		if b.Len() <= maxPreview {
			return b.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("it has more than %d KB even at a small size", maxPreview/1000)
}

// tone is a group of similar colours: those with the same upper five bits in
// each channel.
type tone struct {
	n   int    // pixels
	sum [3]int // of the channels
	key int
}

func toneKey(p []uint8) int { return int(p[0]>>3)<<10 | int(p[1]>>3)<<5 | int(p[2]>>3) }

func (t tone) channel(c int) int { return (t.sum[c] + t.n/2) / t.n }

// quantize reduces an opaque picture to 256 colours by median cut.
func quantize(img *image.RGBA) *image.Paletted {
	counts := make([]tone, 1<<15)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		t := &counts[toneKey(img.Pix[i:])]
		t.n++
		for c := range 3 {
			t.sum[c] += int(img.Pix[i+c])
		}
	}
	var tones []tone
	for key, t := range counts {
		if t.n > 0 {
			t.key = key
			tones = append(tones, t)
		}
	}
	groups := [][]tone{tones}
	for len(groups) < 256 {
		widest, channel, best := -1, 0, 0
		for i, g := range groups {
			if c, spread := widestChannel(g); spread > best {
				widest, channel, best = i, c, spread
			}
		}
		if widest < 0 {
			break // every group is one tone
		}
		low, high := split(groups[widest], channel)
		groups[widest] = low
		groups = append(groups, high)
	}

	out := image.NewPaletted(img.Rect, nil)
	index := make([]uint8, 1<<15)
	for i, g := range groups {
		var all tone
		for _, t := range g {
			index[t.key] = uint8(i)
			all.n += t.n
			for c := range 3 {
				all.sum[c] += t.sum[c]
			}
		}
		if all.n == 0 {
			continue // an empty picture
		}
		out.Palette = append(out.Palette, color.RGBA{
			R: uint8(all.channel(0)), G: uint8(all.channel(1)), B: uint8(all.channel(2)), A: 0xff, //nolint:gosec // a mean of bytes
		})
	}
	for i := range out.Pix {
		out.Pix[i] = index[toneKey(img.Pix[i*4:])]
	}
	return out
}

// widestChannel returns the channel in which the tones differ most, and by how
// much. 0 is a group that cannot be split.
func widestChannel(g []tone) (channel, spread int) {
	for c := range 3 {
		low, high := 255, 0
		for _, t := range g {
			low, high = min(low, t.channel(c)), max(high, t.channel(c))
		}
		if len(g) > 1 && high-low > spread {
			channel, spread = c, high-low
		}
	}
	return channel, spread
}

// split divides a group where half of its pixels are on either side.
func split(g []tone, channel int) (low, high []tone) {
	slices.SortFunc(g, func(a, b tone) int {
		return cmp.Or(cmp.Compare(a.channel(channel), b.channel(channel)), cmp.Compare(a.key, b.key))
	})
	total, below := 0, 0
	for _, t := range g {
		total += t.n
	}
	at := 1
	for i, t := range g[:len(g)-1] {
		at = i + 1
		if below += t.n; below*2 >= total {
			break
		}
	}
	return g[:at:at], g[at:]
}
