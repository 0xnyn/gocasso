package graph

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
	"unicode/utf8"
)

// UTF8 returns a text as UTF-8 without a byte order mark. It is for files that
// went through a shell: ">" writes UTF-16 in Windows PowerShell 5, and other
// tools on Windows put a mark before UTF-8.
//
// UTF-16 is known by its mark, or by a zero byte next to the first character,
// which JSON and DOT cannot have. All other data is returned as it is, also what
// is no text at all; the caller decides what to do with it.
func UTF8(data []byte) []byte {
	if text, ok := bytes.CutPrefix(data, []byte("\xef\xbb\xbf")); ok {
		return text
	}
	if len(data) < 2 || len(data)%2 != 0 {
		return data
	}
	var order binary.ByteOrder
	switch a, b := data[0], data[1]; {
	case a == 0xff && b == 0xfe, a != 0 && b == 0:
		order = binary.LittleEndian
	case a == 0xfe && b == 0xff, a == 0 && b != 0:
		order = binary.BigEndian
	default:
		return data
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	if units[0] == 0xfeff {
		units = units[1:]
	}
	out := make([]byte, 0, len(units))
	for _, r := range utf16.Decode(units) {
		out = utf8.AppendRune(out, r)
	}
	return out
}
