package drawio

import (
	"bytes"
	"strings"
)

// NotXMLError says that a file is something else than a .drawio file: often an
// export of draw.io that has the diagram inside, which cannot be updated.
type NotXMLError struct{ What string }

func (e *NotXMLError) Error() string {
	return "it is " + e.What + ", not a .drawio file, and only that can be updated. Open it in draw.io, " +
		"choose File > Export as > XML, or save it with the ending .drawio, and update that file"
}

// Is makes it an [ErrNotOurs] too.
func (e *NotXMLError) Is(target error) bool { return target == ErrNotOurs }

// otherFormat recognises the formats that draw.io can export, and others that a
// file with the wrong name may have; nil means that it may be a .drawio file.
func otherFormat(data []byte) error {
	const inside = " (draw.io can put a diagram inside one, as in .drawio."
	for _, f := range []struct{ start, what string }{
		{"\x89PNG\r\n\x1a\n", "a PNG picture" + inside + "png)"},
		{"\xff\xd8\xff", "a JPEG picture"},
		{"%PDF-", "a PDF document"},
		{"PK\x03\x04", "a ZIP archive, such as a Visio .vsdx file"},
	} {
		if bytes.HasPrefix(data, []byte(f.start)) {
			return &NotXMLError{f.what}
		}
	}
	switch strings.ToLower(firstElement(data)) {
	case "svg":
		return &NotXMLError{"an SVG picture" + inside + "svg)"}
	case "html":
		return &NotXMLError{"an HTML page"}
	}
	return nil
}

// firstElement returns the name of the first element of a document, without its
// prefix, or "". HTML need not be XML, so this does not parse it.
func firstElement(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	for {
		data = bytes.TrimSpace(data)
		var ok bool
		switch {
		case bytes.HasPrefix(data, []byte("<!--")):
			_, data, ok = bytes.Cut(data, []byte("-->"))
		case bytes.HasPrefix(data, []byte("<?")):
			_, data, ok = bytes.Cut(data, []byte("?>"))
		case bytes.HasPrefix(data, []byte("<!")):
			_, data, ok = bytes.Cut(data, []byte(">"))
		case len(data) > 1 && data[0] == '<':
			name := tagName(data)
			return name[strings.IndexByte(name, ':')+1:]
		}
		if !ok {
			return ""
		}
	}
}
