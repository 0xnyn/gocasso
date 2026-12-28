package icons

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"path"
	"strings"

	"github.com/0xnyn/gocasso/assets"
)

// Images that no resource type names, as paths for [Set.OpenPath].
const (
	// BlankPath is drawn for a type without an icon.
	BlankPath = "generic/blank/blank.png"
	// GenericPath is drawn for a Google Cloud type whose icon file is missing.
	GenericPath = "generic/generic.png"
	// FooterLogoPath is TerraVision's logo, which upstream puts in the footer.
	FooterLogoPath = "terravision/terravision-icon-256.png"
	// FaviconPath is the same logo, which upstream gives its HTML page.
	FaviconPath = "terravision/terravision-icon.svg"
)

// referenceRoot is the folder that image paths in the tables start with.
const referenceRoot = "resource_images/"

// Set finds images. It is read-only after [NewSet] and safe for concurrent use.
type Set struct {
	files  layers
	tables map[string]*Table
	icons  map[string]map[string]string // provider -> type -> path
	blank  []byte                       // for when there is no blank image file
}

// NewSet returns the embedded images. Files in overlay, if it is not nil,
// replace them: overlay has the layout of assets/icons, so that
// aws/compute/ec2.png replaces that icon. It may have only some of the files,
// and files that are not embedded. For a user's directory, pass os.DirFS.
//
// Building a Set copies the tables, so make one per run.
func NewSet(overlay fs.FS) *Set {
	s := &Set{
		tables: map[string]*Table{},
		icons:  map[string]map[string]string{},
		blank:  transparent(256),
	}
	if overlay != nil {
		s.files = append(s.files, overlay)
	}
	s.files = append(s.files, embedded())
	for _, provider := range []string{"aws", "azure", "gcp"} {
		t, err := For(provider)
		if err != nil || t == nil {
			continue
		}
		s.tables[provider] = t
		s.icons[provider] = make(map[string]string, len(t.Icons))
		for _, i := range t.Icons {
			file := i.Icon + ".png"
			if folder, _, _ := strings.Cut(i.Icon, "/"); !isTopFolder(folder) {
				file = provider + "/" + file
			}
			s.icons[provider][i.Type] = file
		}
	}
	return s
}

// embedded returns the images in the binary.
func embedded() fs.FS {
	if !assets.HasIcons() {
		return assets.Icons()
	}
	icons, err := fs.Sub(assets.Icons(), "icons")
	if err != nil {
		panic(err) // only if "icons" were not a valid path
	}
	return icons
}

// HasEmbedded reports whether this build has icons. Without them (the noicons
// build tag) only an overlay provides any, and everything else is blank.
func HasEmbedded() bool { return assets.HasIcons() }

// Resolution says how an image was found.
type Resolution int

// The resolutions, best first.
const (
	// ResolvedOwn is the image that was asked for.
	ResolvedOwn Resolution = iota + 1
	// ResolvedUnique is Google Cloud's product icon with the file name of the
	// category icon that the table has for the type.
	ResolvedUnique
	// ResolvedGeneric is the placeholder for Google Cloud icons.
	ResolvedGeneric
	// ResolvedBlank is an empty image.
	ResolvedBlank
)

// Meta describes an image.
type Meta struct {
	// Path is the file in [Set.FS], such as aws/compute/ec2.png. It is
	// BlankPath for the blank image even if there is no such file.
	Path string
	// MediaType is image/png or image/svg+xml.
	MediaType string
	// Width and Height are in pixels. Azure and Google Cloud icons are drawn at
	// this size; AWS icons are scaled to their node.
	Width, Height int
	// Resolution says whether this is the image asked for or a substitute.
	Resolution Resolution
	// Warning is a message for the user, or empty. The same request always gives
	// the same warning: showing it once is up to the caller.
	Warning string
}

// Open returns the icon of a resource type in a diagram of a provider, and
// whether the type has one. If not, the image is a placeholder. It is never
// empty.
//
// The order is upstream's (Node._load_icon and _node_class_for):
//
//   - A type that is not in the provider's table is blank, with a warning. That
//     includes types of other providers.
//   - For Google Cloud, the file name of the type's icon is looked up in
//     gcp/unique, then in the icon's own folder; then comes the generic icon.
//   - For AWS and Azure it is the type's icon. If the file is missing, upstream
//     has no image; here it is blank.
func (s *Set) Open(provider, resourceType string) (data []byte, meta Meta, ok bool) {
	provider = strings.ToLower(provider)
	file, mapped := s.icons[provider][resourceType]
	if !mapped {
		data, meta = s.openBlank()
		meta.Warning = fmt.Sprintf("no icon for %q, drawing a generic node", resourceType)
		return data, meta, false
	}

	type candidate struct {
		file       string
		resolution Resolution
	}
	candidates := []candidate{{file, ResolvedOwn}}
	if provider == "gcp" {
		candidates = append(candidates, candidate{GenericPath, ResolvedGeneric})
		if unique := "gcp/unique/" + path.Base(file); unique != file {
			candidates = append([]candidate{{unique, ResolvedUnique}}, candidates...)
		}
	}
	var warnings []string
	for _, c := range candidates {
		data, meta, warning := s.read(c.file)
		if warning != "" {
			warnings = append(warnings, warning)
		}
		if data == nil {
			continue
		}
		meta.Resolution = c.resolution
		meta.Warning = strings.Join(warnings, "; ")
		return data, meta, c.resolution != ResolvedGeneric
	}
	data, meta = s.openBlank()
	meta.Warning = strings.Join(warnings, "; ")
	return data, meta, false
}

// OpenPath returns an image by its path, and whether it exists. If not, the
// image is blank. The path is as in [Set.FS], or as in the tables: with
// resource_images/ in front, like the result of [Table.IconPath] and the icon of
// a link between boxes.
func (s *Set) OpenPath(name string) (data []byte, meta Meta, ok bool) {
	data, meta, warning := s.read(strings.TrimPrefix(name, referenceRoot))
	if data == nil {
		data, meta = s.openBlank()
	}
	meta.Warning = warning
	return data, meta, meta.Resolution == ResolvedOwn
}

// OpenContainer returns the image in the label of a box, and whether it exists.
// The label text matters for classes with variants: an AWS subnet whose label
// contains "Public" has its own icon. The data is nil if the class does not
// exist or has no image, and blank if the file is missing.
func (s *Set) OpenContainer(provider, class, label string) (data []byte, meta Meta, ok bool) {
	t := s.tables[strings.ToLower(provider)]
	if t == nil {
		return nil, Meta{}, false
	}
	c := t.Class(class)
	if c == nil {
		return nil, Meta{}, false
	}
	image := c.Image(label)
	if image == "" {
		return nil, Meta{}, false
	}
	return s.OpenPath(image)
}

// OpenLogo returns the logo on a provider's cloud boundary, and whether it
// exists. The data is nil for an unknown provider.
func (s *Set) OpenLogo(provider string) (data []byte, meta Meta, ok bool) {
	return s.OpenContainer(provider, strings.ToUpper(provider)+"Group", "")
}

// FS returns the images as a file system: the overlay's files above the
// embedded ones. It has no manifest and no licence texts.
func (s *Set) FS() fs.FS { return s.files }

// read returns a usable image file, or nil. The warning is for a file that is
// there but cannot be used; the next layer's file replaces it.
func (s *Set) read(name string) (data []byte, meta Meta, warning string) {
	var warnings []string
	for _, layer := range s.files {
		data, err := fs.ReadFile(layer, name)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
			continue
		}
		if err == nil {
			meta = Meta{Path: name, Resolution: ResolvedOwn}
			meta.MediaType, meta.Width, meta.Height, err = ImageInfo(data)
			if err == nil {
				return data, meta, strings.Join(warnings, "; ")
			}
		}
		warnings = append(warnings, fmt.Sprintf("cannot use the icon %s: %v", name, err))
	}
	return nil, Meta{}, strings.Join(warnings, "; ")
}

func (s *Set) openBlank() ([]byte, Meta) {
	data, meta, _ := s.read(BlankPath)
	if data == nil {
		data = bytes.Clone(s.blank)
		meta = Meta{Path: BlankPath}
		meta.MediaType, meta.Width, meta.Height, _ = ImageInfo(data) // our own image
	}
	meta.Resolution = ResolvedBlank
	return data, meta
}

// transparent returns an empty PNG image.
func transparent(size int) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, size, size))); err != nil {
		panic(err) // a buffer accepts every write
	}
	return out.Bytes()
}
