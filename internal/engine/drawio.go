package engine

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/render/drawio"
)

// DrawIOOptions are the choices for the drawio format.
type DrawIOOptions struct {
	// Existing is the content of a draw.io file of the same project, to bring up
	// to date without losing what was done by hand (--update); nil is none.
	Existing []byte
	// KeepRemoved keeps what is gone from the code, faded (--keep-removed), and
	// RestoreDeleted brings back what was deleted by hand (--restore-deleted).
	KeepRemoved, RestoreDeleted bool
	// Force updates a file that seems to be the diagram of another project
	// (--update-force). Without it that is a [ForeignDrawIOError].
	Force bool
	// Settings are choices that the file remembers for later updates, by the names
	// of the flags of the command line. [Render] adds those of its own options.
	Settings map[string]string
	// Source tells the project from others; see [SourceID].
	Source string
	// Plain leaves out what a later update needs to know. It is for tests.
	Plain bool
}

// DrawIOReport says what an update did.
type DrawIOReport = drawio.MergeReport

// ForeignDrawIOError says that a file to update seems to be the diagram of another
// project.
type ForeignDrawIOError = drawio.ForeignError

// NotDrawIOError says that a file to update is a picture or something else.
type NotDrawIOError = drawio.NotXMLError

// DrawIOSettings returns the settings that a draw.io file remembers, and an error
// if it cannot be updated.
func DrawIOSettings(existing []byte) (map[string]string, error) {
	x, err := drawio.Inspect(existing)
	return x.Settings, err
}

// SourceID tells a source from others, wherever it is: a digest of the last part
// of its path, or of its URL without passwords.
func SourceID(source, workDir string) string {
	name := SourceLabel(source)
	if !strings.Contains(source, "://") && !strings.Contains(source, "::") && !strings.Contains(source, "@") {
		if !filepath.IsAbs(source) {
			source = filepath.Join(workDir, source)
		}
		name = path.Base(filepath.ToSlash(filepath.Clean(source)))
	}
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:6])
}

// ElsewhereFile starts the recorded name of a file that was not in the working
// directory. The path of such a file may say who made a diagram, so it is left out.
const ElsewhereFile = ".../"

// RecordedFile is the name of a file as a diagram remembers it in its settings.
func RecordedFile(name, workDir string) string {
	if name == "" {
		return ""
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(workDir, name)
	}
	if short, err := filepath.Rel(workDir, name); err == nil && filepath.IsLocal(short) {
		return filepath.ToSlash(short)
	}
	return ElsewhereFile + filepath.Base(name)
}

// origin says how a drawing was made.
func (o *DrawIOOptions) origin(opt RenderOptions) drawio.Origin {
	settings := map[string]string{}
	add := func(name, value string) {
		if value != "" {
			settings[name] = value
		}
	}
	number := func(v int) string {
		if v == 0 {
			return ""
		}
		return strconv.Itoa(v)
	}
	add("title", opt.Title)
	add("fontsize", number(opt.FontSize))
	add("iconsize", number(opt.IconSize))
	switch opt.Names {
	case PrettyNames:
	case AddressNames:
		add("use-tf-names", "true")
	case ResourceNames:
		add("use-resource-names", "true")
	}
	if cmp.Or(opt.Layout, DefaultLayout) != DefaultLayout {
		add("layout", opt.Layout)
	}
	if opt.Reference {
		add("compat", CompatTerraVision)
	}
	if o == nil {
		return drawio.Origin{Settings: settings}
	}
	maps.Copy(settings, o.Settings)
	return drawio.Origin{Settings: settings, Source: o.Source}
}

// lastTime is the time in the footer of the file to update, or "".
func (o *DrawIOOptions) lastTime() (string, error) {
	if o == nil || o.Existing == nil {
		return "", nil
	}
	x, err := drawio.Inspect(o.Existing)
	return x.Timestamp, err
}

// finish makes a file of an export: a new one, or an update.
func (o *DrawIOOptions) finish(export []byte, from drawio.Origin) ([]byte, *DrawIOReport, error) {
	switch {
	case o != nil && o.Existing != nil:
		return drawio.Merge(o.Existing, export, drawio.MergeOptions{
			KeepRemoved: o.KeepRemoved, RestoreDeleted: o.RestoreDeleted, Force: o.Force, Origin: from,
		})
	case o != nil && o.Plain:
		return export, nil, nil
	}
	data, err := drawio.Stamp(export, from)
	return data, nil, err
}
