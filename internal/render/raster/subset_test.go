package raster

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/go-text/typesetting/font"
)

// outlines returns the data of each glyph of a TrueType font.
func outlines(t *testing.T, file []byte) [][]byte {
	t.Helper()
	be := binary.BigEndian
	tables := map[string][]byte{}
	for i := range int(be.Uint16(file[4:])) {
		e := file[12+16*i:]
		tables[string(e[:4])] = file[be.Uint32(e[8:]):][:be.Uint32(e[12:])]
	}
	if be.Uint16(tables["head"][50:]) != 1 {
		t.Fatal("loca does not have 32 bits")
	}
	var out [][]byte
	loca := tables["loca"]
	for ; len(loca) >= 8; loca = loca[4:] {
		out = append(out, tables["glyf"][be.Uint32(loca):be.Uint32(loca[4:])])
	}
	return out
}

func TestSubset(t *testing.T) {
	t.Parallel()
	f, err := newFonts([]string{})
	if err != nil {
		t.Fatal(err)
	}
	face := f.regular.face
	id := func(r rune) font.GID {
		g, _ := face.NominalGlyph(r)
		return g
	}
	small, err := subset(f.regular.data, []font.GID{id('A'), id('\u00e9')})
	if err != nil {
		t.Fatal(err)
	}
	if len(small) > len(f.regular.data)/5 {
		t.Errorf("%d of %d bytes are left", len(small), len(f.regular.data))
	}
	if checksum(small) != 0xB1B0AFBA {
		t.Error("the checksum is wrong")
	}
	full := outlines(t, f.regular.data)
	kept := 0
	for i, g := range outlines(t, small) {
		if len(g) == 0 {
			continue
		}
		kept++
		if !bytes.HasPrefix(g, full[i]) {
			t.Errorf("glyph %d has changed", i)
		}
		parts, ok := components(g)
		if !ok {
			t.Errorf("glyph %d is broken", i)
		}
		if i == int(id('\u00e9')) && (len(parts) != 2 || !slices.Contains(parts, int(id('e')))) {
			t.Errorf("the letter is made of %v", parts)
		}
	}
	if kept != 5 { // A, the letter and its two parts, and glyph 0
		t.Errorf("%d glyphs are left", kept)
	}
}

func TestSubsetBroken(t *testing.T) {
	t.Parallel()
	f, err := newFonts([]string{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := subset(f.regular.data, []font.GID{60000}); err == nil {
		t.Error("a glyph that is not there is found")
	}
	for n := range 400 {
		if _, err := subset(f.regular.data[:n], nil); err == nil {
			t.Fatalf("a font of %d bytes is accepted", n)
		}
	}
}
