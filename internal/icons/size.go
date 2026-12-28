package icons

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
)

const (
	mediaPNG = "image/png"
	mediaSVG = "image/svg+xml"
)

// PNGSize returns the pixel size of a PNG image from its header, without
// decoding the image.
func PNGSize(data []byte) (width, height int, err error) {
	// The signature, then the IHDR chunk: length, name, width, height, and
	// nine more bytes with its checksum
	const (
		start = "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"
		end   = len(start) + 8 + 9
	)
	if len(data) < end || string(data[:len(start)]) != start {
		return 0, 0, errors.New("not a PNG image")
	}
	w := binary.BigEndian.Uint32(data[len(start):])
	h := binary.BigEndian.Uint32(data[len(start)+4:])
	const most = 1<<31 - 1 // the PNG specification's limit
	if w == 0 || h == 0 || w > most || h > most {
		return 0, 0, fmt.Errorf("a PNG image cannot be %d x %d pixels", w, h)
	}
	return int(w), int(h), nil
}

// ImageInfo returns the media type and pixel size of a PNG or SVG image. An
// SVG image must have a width and height in pixels.
func ImageInfo(data []byte) (mediaType string, width, height int, err error) {
	if width, height, err = PNGSize(data); err == nil {
		return mediaPNG, width, height, nil
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("<svg")) {
		return "", 0, 0, errors.New("neither a PNG nor an SVG image")
	}
	width, height, err = svgSize(data)
	return mediaSVG, width, height, err
}

func svgSize(data []byte) (width, height int, err error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return 0, 0, fmt.Errorf("SVG image: %w", err)
		}
		root, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range root.Attr {
			switch a.Name.Local {
			case "width":
				width, err = strconv.Atoi(a.Value)
			case "height":
				height, err = strconv.Atoi(a.Value)
			}
			if err != nil {
				return 0, 0, fmt.Errorf("SVG image: %w", err)
			}
		}
		if width <= 0 || height <= 0 {
			return 0, 0, errors.New("SVG image without a size in pixels")
		}
		return width, height, nil
	}
}
