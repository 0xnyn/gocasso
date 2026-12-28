package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
)

// sources is sources.json: what the -reference and -from-vendor modes found, so
// that the output can be regenerated without a checkout or a download. All
// image paths are relative to assets/icons, which is laid out like the
// reference's resource_images.
type sources struct {
	Comment   string          `json:"comment"`
	Reference referenceRecord `json:"reference"`
	Vendor    vendorRecord    `json:"vendor"`
}

type referenceRecord struct {
	Commit string `json:"commit"`
	// Renderer lists the images that drawing code loads by name.
	Renderer []rendererImage `json:"renderer"`
	// SHA256 has the hash of each needed image.
	SHA256 map[string]string `json:"sha256"`
	// Images counts all images in the reference, by top folder.
	Images map[string]tally `json:"images"`
	// Missing lists images that the reference's code names but does not have.
	Missing []string `json:"missing"`
	// NeverDrawn lists images that code outside the icon and container classes
	// names, but that no drawing uses.
	NeverDrawn []string `json:"never_drawn"`
}

// rendererImage is an image that drawing code loads by name.
type rendererImage struct {
	Role string `json:"role"`
	Path string `json:"path"`
	// Evidence is the file and line in the reference.
	Evidence string `json:"evidence"`
}

type tally struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

type vendorRecord struct {
	Packs []packRecord `json:"packs"`
	// Files maps an image to the pack file it was made from.
	Files map[string]packFile `json:"files"`
	// Diagrams maps an image to the identical file of mingrammer/diagrams, for
	// images that are not in a pack.
	Diagrams map[string]string `json:"diagrams"`
}

type packRecord struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	Icons    int    `json:"icons"`
}

// packFile is where an image comes from in a pack.
type packFile struct {
	Pack   string `json:"pack"`
	Member string `json:"member"`
	// Kind is service, resource, category or group for AWS, service for Azure,
	// and category or unique for Google Cloud.
	Kind string `json:"kind"`
	// Match says how the image relates to the pack's files.
	Match match `json:"match"`
}

// match says how an image can be made from a pack.
type match string

const (
	// matchBytes: some file of the pack has the same bytes.
	matchBytes match = "same-bytes"
	// matchPixels: some PNG of the pack has the same pixels.
	matchPixels match = "same-pixels"
	// matchRender: only by rendering the pack's SVG.
	matchRender match = "rendered-from-svg"
)

func readSources(root string) (*sources, error) {
	s := &sources{}
	data, err := fs.ReadFile(os.DirFS(root), sourcesFile)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s: %w", sourcesFile, err)
	}
	return s, nil
}

func (s *sources) write(root string) error {
	s.Comment = "Written by tools/icongen -reference and -from-vendor. Do not edit."
	data, err := encodeJSON(s)
	if err != nil {
		return err
	}
	return writeIfChanged(root, sourcesFile, data)
}

// encodeJSON indents by one space and keeps & < > readable.
func encodeJSON(v any) ([]byte, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	err := e.Encode(v)
	return out.Bytes(), err
}
