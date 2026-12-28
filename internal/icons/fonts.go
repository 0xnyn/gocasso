package icons

import "github.com/0xnyn/gocasso/assets"

// Font is a font file for diagram text.
type Font struct {
	// Family is the name to give in SVG and draw.io output.
	Family string
	// Fallbacks are families with the same character widths, for a viewer that
	// does not have Family: text measured with this font fits in them too.
	Fallbacks []string
	// Weight is the CSS font weight: 400 or 700.
	Weight int
	// Version is the release the file is from.
	Version string
	// MediaType is the type of Data.
	MediaType string
	// Data is the font file, unmodified.
	Data []byte
}

// FontRegular returns the font of normal text. Each call copies the file, so
// call it once and keep the result.
func FontRegular() Font { return liberationSans(400, assets.FontRegular()) }

// FontBold returns the font of bold text. Each call copies the file, so call
// it once and keep the result.
func FontBold() Font { return liberationSans(700, assets.FontBold()) }

// FontLicence returns the copyright notice and licence text of both fonts.
func FontLicence() string { return assets.FontLicence() }

func liberationSans(weight int, data []byte) Font {
	return Font{
		Family:    "Liberation Sans",
		Fallbacks: []string{"Arial", "Helvetica"},
		Weight:    weight,
		Version:   "2.1.5",
		MediaType: "font/ttf",
		Data:      data,
	}
}
