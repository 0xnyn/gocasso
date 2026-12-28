package drawio

import (
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/scene"
)

// The sources of a picture, by the names in the documentation.
const (
	Native   = "native"
	Embedded = "embedded"
	Generic  = "generic"
)

// Look is what the tests need to know about a shape.
type Look struct {
	Source, Style string
	W, H          float64
}

// Looks finds the shapes of a provider's resource types.
type Looks struct {
	lib *library
	set *icons.Set
}

// NewLooks returns the shapes of a provider.
func NewLooks(provider string) (*Looks, error) {
	lib, err := newLibrary(provider, nil)
	return &Looks{lib, icons.NewSet(nil)}, err
}

// Of returns the shape that a resource of a type is drawn with.
func (l *Looks) Of(resourceType string) Look {
	data, meta, _ := l.set.Open(l.lib.provider, resourceType)
	l.lib.images = append(l.lib.images, scene.Image{Path: meta.Path, MediaType: meta.MediaType, Data: data})
	s := l.lib.find(resourceType, len(l.lib.images)-1)
	names := map[source]string{native: Native, embedded: Embedded, generic: Generic}
	return Look{names[s.source], s.style.String(), s.w, s.h}
}

// Knows reports whether draw.io has the shape that a table names.
func (l *Looks) Knows(name string) bool {
	_, ok := l.lib.native(name)
	return ok
}
