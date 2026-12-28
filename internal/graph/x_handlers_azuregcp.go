package graph

import (
	"math/big"
	"strings"
	"unicode"
)

// maxIntDigits is Python's limit on the length of a decimal text for int().
const maxIntDigits = 4300

// PyInt is int(text). White space around the number, a sign, digits of any
// script and single underscores between digits are allowed; for anything else,
// where Python raises ValueError, it returns false.
//
// Unlike for str.strip, the separators U+001C to U+001F are not white space.
func PyInt(text string) (*big.Int, bool) {
	text = strings.TrimFunc(text, func(r rune) bool { return pySpaceRune(r) && (r < 0x1c || r > 0x1f) })
	digits := text
	if text != "" && (text[0] == '-' || text[0] == '+') {
		digits = text[1:]
	}
	var ascii strings.Builder
	afterDigit := false
	for _, r := range digits {
		if r == '_' && afterDigit {
			afterDigit = false
			continue
		}
		d, ok := decimalDigit(r)
		if !ok {
			return nil, false
		}
		ascii.WriteByte(d)
		afterDigit = true
	}
	if !afterDigit || ascii.Len() > maxIntDigits { // empty, or an underscore at the end
		return nil, false
	}
	n, ok := new(big.Int).SetString(ascii.String(), 10)
	if ok && text[0] == '-' {
		n.Neg(n)
	}
	return n, ok
}

// decimalDigit returns the ASCII form of a decimal digit. Unicode has them in
// runs of ten, and the ranges of the table start with a zero.
func decimalDigit(r rune) (byte, bool) {
	const ascii = "0123456789"
	for _, digits := range unicode.Nd.R16 {
		if lo := rune(digits.Lo); r >= lo && r <= rune(digits.Hi) {
			return ascii[(r-lo)%10], true
		}
	}
	for _, digits := range unicode.Nd.R32 {
		if lo := rune(digits.Lo); r >= lo && r <= rune(digits.Hi) { //nolint:gosec // G115: code points fit a rune
			return ascii[(r-lo)%10], true
		}
	}
	return 0, false
}
