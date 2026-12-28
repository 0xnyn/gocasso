package graph

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestUTF8(t *testing.T) {
	t.Parallel()
	const text = "{\"aws_vpc.a\": [], \"name\": \"Zürich 東京 😀\"}\r\n"
	encode := func(order binary.AppendByteOrder, s string) string {
		var out []byte
		for _, u := range utf16.Encode([]rune(s)) {
			out = order.AppendUint16(out, u)
		}
		return string(out)
	}
	for name, data := range map[string]string{
		"UTF-8":              text,
		"UTF-8 with a mark":  "\ufeff" + text,
		"UTF-16 LE":          encode(binary.LittleEndian, "\ufeff"+text),
		"UTF-16 BE":          encode(binary.BigEndian, "\ufeff"+text),
		"UTF-16 LE, no mark": encode(binary.LittleEndian, text),
		"UTF-16 BE, no mark": encode(binary.BigEndian, text),
	} {
		if got := string(UTF8([]byte(data))); got != text {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, other := range []string{"", "{", "PK\x03\x04", "\xff", "{\xff}", "\x00\x00", "\xff\xfe{"} {
		if got := string(UTF8([]byte(other))); got != other {
			t.Errorf("%q became %q", other, got)
		}
	}
}
