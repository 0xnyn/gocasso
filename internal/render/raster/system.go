package raster

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
)

// The bundled font has Latin, Greek, Cyrillic and Hebrew letters. For others,
// such as Chinese ones, a font that has them all is larger than the rest of the
// program. Browsers and SVG viewers take one of the system; so does this
// package, if there is one that it knows. None is needed.

// SystemFontDirs returns the folders where this system keeps its fonts.
func SystemFontDirs() []string {
	home, _ := os.UserHomeDir() // "" leaves out the user's own
	in := func(root string, parts ...string) string {
		if root == "" {
			return ""
		}
		return filepath.Join(append([]string{root}, parts...)...)
	}
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		dirs = []string{"/System/Library/Fonts", "/Library/Fonts", in(home, "Library", "Fonts")}
	case "windows":
		dirs = []string{in(os.Getenv("WINDIR"), "Fonts"), in(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts")}
	default:
		dirs = []string{"/usr/share/fonts", "/usr/local/share/fonts", in(home, ".local", "share", "fonts"), in(home, ".fonts")}
	}
	return slices.DeleteFunc(dirs, func(d string) bool { return d == "" })
}

// wanted are the beginnings of the names of font files, without spaces and in
// lower case, best first. Fonts for many scripts come before those for one.
func wanted() []string {
	return []string{
		"notosanscjk", "sourcehansans", "hiraginosansgb", "pingfang", "applesdgothicneo", "msyh", "yugothm", "meiryo", "malgun",
		"wqy", "droidsansfallback", "arialunicode", "arialuni",
		"notosans", "segoeui", "nirmala", "leelawui", "geezapro", "kohinoor", "thonburi", "applesymbols", "seguisym", "dejavusans", "freesans",
	}
}

// Limits, so that a folder with thousands of fonts does not cost much.
const (
	mostFiles    = 20000 // looked at by name
	mostFonts    = 60    // opened for one drawing
	largestFont  = 200 << 20
	missingFonts = "Noto Sans, or Noto Sans CJK for Chinese, Japanese and Korean"
)

// systemFonts finds fonts for characters that the bundled one lacks. It looks
// only when it is asked for the first of them.
type systemFonts struct {
	dirs   []string
	listed bool
	files  []string
	faces  []*typeface
	known  map[rune]*typeface
}

// face returns a font with outlines for a character, or nil.
func (f *systemFonts) face(r rune) *typeface {
	if t, ok := f.known[r]; ok {
		return t
	}
	if f.known == nil {
		f.known = map[rune]*typeface{}
	}
	f.known[r] = nil
	for _, t := range f.faces {
		if draws(t.face, r) {
			f.known[r] = t
			return t
		}
	}
	if !f.listed {
		f.listed = true
		f.files = fontFiles(f.dirs)
	}
	for len(f.files) > 0 {
		file := f.files[0]
		f.files = f.files[1:]
		face := openFont(file)
		if face == nil {
			continue
		}
		t := &typeface{face: face, name: filepath.Base(file), system: true}
		f.faces = append(f.faces, t)
		if draws(face, r) {
			f.known[r] = t
			return t
		}
	}
	return nil
}

// draws reports whether a font has an outline for a character. Fonts for emoji
// have pictures instead.
func draws(face *font.Face, r rune) bool {
	id, ok := face.NominalGlyph(r)
	if !ok || id == 0 {
		return false
	}
	o, ok := face.GlyphData(id).(font.GlyphOutline)
	return ok && len(o.Segments) > 0
}

// fontFiles lists the files with a name that is wanted, the best first.
func fontFiles(dirs []string) []string {
	type match struct {
		rank       int
		name, path string
	}
	names := wanted()
	var found []match
	seen := 0
	for _, dir := range dirs {
		// A folder that is missing or closed to us has no fonts.
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if seen++; seen > mostFiles {
				return filepath.SkipAll
			}
			if err != nil || d.IsDir() {
				return nil //nolint:nilerr // as above
			}
			name := strings.ReplaceAll(strings.ToLower(d.Name()), " ", "")
			switch filepath.Ext(name) {
			case ".ttf", ".otf", ".ttc", ".otc":
			default:
				return nil
			}
			for _, style := range []string{"bold", "italic", "oblique", "light", "thin", "black", "medium", "mono", "condensed"} {
				if strings.Contains(name, style) {
					return nil
				}
			}
			if rank := slices.IndexFunc(names, func(n string) bool { return strings.HasPrefix(name, n) }); rank >= 0 {
				found = append(found, match{rank, name, path})
			}
			return nil
		})
	}
	slices.SortStableFunc(found, func(a, b match) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(a.name, b.name)
	})
	var files []string
	for _, m := range found[:min(mostFonts, len(found))] {
		files = append(files, m.path)
	}
	return files
}

// openFont reads the first font of a file, or returns nil if it cannot.
func openFont(path string) (face *font.Face) {
	defer func() {
		if recover() != nil { // a damaged font must not stop a drawing
			face = nil
		}
	}()
	file, err := os.Open(path) //nolint:gosec // a font of the system, only read
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > largestFont {
		return nil
	}
	loaders, err := opentype.NewLoaders(file)
	if err != nil || len(loaders) == 0 {
		return nil
	}
	f, err := font.NewFont(loaders[0])
	if err != nil {
		return nil
	}
	return font.NewFace(f)
}
