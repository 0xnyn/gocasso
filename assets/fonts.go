package assets

import _ "embed" // for the font files

//go:embed fonts/LiberationSans-Regular.ttf
var fontRegular string

//go:embed fonts/LiberationSans-Bold.ttf
var fontBold string

//go:embed fonts/LICENSE
var fontLicence string

// FontRegular returns a new copy of Liberation Sans Regular, a TrueType file.
func FontRegular() []byte { return []byte(fontRegular) }

// FontBold returns a new copy of Liberation Sans Bold, a TrueType file.
func FontBold() []byte { return []byte(fontBold) }

// FontLicence returns the fonts' copyright notice and licence text, which must
// accompany every copy of them.
func FontLicence() string { return fontLicence }
