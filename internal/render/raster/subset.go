package raster

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"maps"
	"slices"

	"github.com/go-text/typesetting/font"
)

// subsetTag returns the six letters that tell parts of one font apart.
func subsetTag(ids []font.GID) string {
	h := crc32.NewIEEE()
	for _, id := range ids {
		_ = binary.Write(h, binary.BigEndian, uint32(id)) // a hash does not fail
	}
	tag := []byte("AAAAAA")
	for i, sum := 0, h.Sum32(); i < len(tag); i, sum = i+1, sum/26 {
		tag[i] += byte(sum % 26)
	}
	return string(tag)
}

// subset returns a TrueType font with the outlines of some glyphs only. The
// glyphs keep their numbers; the others become empty. It has just the tables
// that PDF needs.
func subset(file []byte, ids []font.GID) ([]byte, error) {
	bad := errors.New("not a usable TrueType font")
	be := binary.BigEndian
	if len(file) < 12 || be.Uint32(file) != 0x00010000 {
		return nil, bad
	}
	tables := map[string][]byte{}
	for i := range int(be.Uint16(file[4:])) {
		if 12+16*i+16 > len(file) {
			return nil, bad
		}
		entry := file[12+16*i:]
		start, size := uint64(be.Uint32(entry[8:])), uint64(be.Uint32(entry[12:]))
		if start+size > uint64(len(file)) {
			return nil, bad
		}
		tables[string(entry[:4])] = file[start : start+size]
	}
	out := map[string][]byte{}
	for _, name := range []string{"head", "hhea", "hmtx", "maxp", "cvt ", "fpgm", "prep"} {
		if t, ok := tables[name]; ok {
			out[name] = slices.Clone(t)
		}
	}
	head, loca, glyf := out["head"], tables["loca"], tables["glyf"]
	if len(head) < 54 || len(out["maxp"]) < 6 || len(out["hhea"]) == 0 || len(out["hmtx"]) == 0 {
		return nil, bad
	}
	count, long := int(be.Uint16(out["maxp"][4:])), be.Uint16(head[50:]) != 0
	offset := func(i int) int {
		if long {
			return int(be.Uint32(loca[4*i:]))
		}
		return 2 * int(be.Uint16(loca[2*i:]))
	}
	if width := map[bool]int{false: 2, true: 4}[long]; len(loca) < width*(count+1) {
		return nil, bad
	}
	outline := func(id int) ([]byte, bool) {
		if id < 0 || id >= count {
			return nil, false
		}
		a, b := offset(id), offset(id+1)
		if a > b || b > len(glyf) {
			return nil, false
		}
		return glyf[a:b], true
	}

	// Letters with accents are made of other glyphs. Glyph 0 stands for
	// characters that are missing and has to be there.
	keep, todo := map[int]bool{}, []int{0}
	for _, id := range ids {
		todo = append(todo, int(id))
	}
	for len(todo) > 0 {
		id := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if keep[id] {
			continue
		}
		g, ok := outline(id)
		if !ok {
			return nil, bad
		}
		keep[id] = true
		parts, ok := components(g)
		if !ok {
			return nil, bad
		}
		todo = append(todo, parts...)
	}

	var outlines []byte
	places := make([]byte, 0, 4*(count+1))
	for id := range count {
		places = be.AppendUint32(places, uint32(len(outlines))) //nolint:gosec // smaller than the font
		if keep[id] {
			g, _ := outline(id)
			outlines = append(outlines, g...)
			for len(outlines)%4 != 0 {
				outlines = append(outlines, 0)
			}
		}
	}
	out["glyf"], out["loca"] = outlines, be.AppendUint32(places, uint32(len(outlines))) //nolint:gosec // as above
	be.PutUint16(head[50:], 1)                                                          // loca has 32 bits
	be.PutUint32(head[8:], 0)

	names := slices.Sorted(maps.Keys(out))
	power := 0
	for 2<<power <= len(names) {
		power++
	}
	file = be.AppendUint32(nil, 0x00010000)
	for _, v := range []int{len(names), 16 << power, power, 16*len(names) - 16<<power} {
		file = be.AppendUint16(file, uint16(v)) //nolint:gosec // there are nine tables
	}
	at := len(file) + 16*len(names)
	var body []byte
	adjust := 0
	for _, name := range names {
		if name == "head" {
			adjust = at + len(body) + 8
		}
		t := out[name]
		size := len(t)
		for len(t)%4 != 0 {
			t = append(t, 0)
		}
		file = append(file, name...)
		file = be.AppendUint32(file, checksum(t))
		file = be.AppendUint32(file, uint32(at+len(body))) //nolint:gosec // as above
		file = be.AppendUint32(file, uint32(size))         //nolint:gosec // as above
		body = append(body, t...)
	}
	file = append(file, body...)
	be.PutUint32(file[adjust:], 0xB1B0AFBA-checksum(file))
	return file, nil
}

// components returns the glyphs that a glyph is made of, none for most.
func components(g []byte) (ids []int, ok bool) {
	be := binary.BigEndian
	if len(g) == 0 {
		return nil, true
	}
	if len(g) < 10 {
		return nil, false
	}
	if int16(be.Uint16(g)) >= 0 { //nolint:gosec // the number of contours has a sign
		return nil, true
	}
	const words, scaled, more, scaledXY, matrix = 1, 8, 0x20, 0x40, 0x80
	for at := 10; ; {
		if at+4 > len(g) {
			return nil, false
		}
		flags := be.Uint16(g[at:])
		ids = append(ids, int(be.Uint16(g[at+2:])))
		at += 6
		if flags&words != 0 {
			at += 2
		}
		switch {
		case flags&scaled != 0:
			at += 2
		case flags&scaledXY != 0:
			at += 4
		case flags&matrix != 0:
			at += 8
		}
		if flags&more == 0 {
			return ids, true
		}
	}
}

// checksum is that of the TrueType format: the sum of all words.
func checksum(b []byte) uint32 {
	var sum uint32
	for ; len(b) >= 4; b = b[4:] {
		sum += binary.BigEndian.Uint32(b)
	}
	return sum
}
