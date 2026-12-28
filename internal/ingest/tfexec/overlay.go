package tfexec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// defaultMaxCopy is the most that an overlay copies.
const defaultMaxCopy = 1 << 30

// TooLargeError means that a folder has more data than an overlay may copy.
type TooLargeError struct {
	Dir   string
	Limit int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("%s holds more than %d MiB, too much to copy for a plan. Move large files out of "+
		"the module's folder, or run in place, which writes into it for the time of the run", e.Dir, e.Limit>>20)
}

// overlay is a private folder that stands in for a root module, so that the
// engine and its providers can write there and not into the user's files.
//
// Every folder above the module is recreated in it, with links to whatever else
// is there. So "../" leads to the same things as in the source, and removing the
// overlay's path from the front of a path in it gives the real one.
//
// What it cannot prevent is writing through a link: into a folder that is linked
// from within a module, or by "../" into one that is not a local module.
type overlay struct {
	top  string // the folder that stands for the root of the file system
	dir  string // stands for the root module
	root string // the root module, without symbolic links
	left int64  // how much may still be copied
	max  int64
	// copied are the real folders that were copied with all they contain.
	copied []string
}

// newOverlay makes an overlay in top, which must not exist, with a copy of the
// root module.
func newOverlay(root, top string, limit int64) (*overlay, error) {
	if limit <= 0 {
		limit = defaultMaxCopy
	}
	o := &overlay{top: top, root: root, left: limit, max: limit}
	if root == volume(root) {
		return nil, errors.New("the root of the file system cannot be copied")
	}
	o.dir = o.inside(root)
	if err := os.MkdirAll(top, 0o700); err != nil {
		return nil, err
	}
	return o, o.copyDir(root)
}

// volume is the start of an absolute path: "/", or "C:\".
func volume(path string) string { return filepath.VolumeName(path) + string(filepath.Separator) }

// inside returns the place of a real path in the overlay.
func (o *overlay) inside(path string) string {
	return filepath.Join(o.top, driveFolder(filepath.VolumeName(path), filepath.VolumeName(o.root)), strings.TrimPrefix(path, volume(path)))
}

// driveFolder is the folder in the overlay for what is on a drive: none for the
// one with the root module, and so for all of a system without drives. Another
// has its own, or D:\mod and C:\mod would be in one place.
func driveFolder(drive, ofRoot string) string {
	if strings.EqualFold(drive, ofRoot) {
		return ""
	}
	return "drive-" + strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:?.`, r) {
			return '-'
		}
		return r
	}, strings.ToLower(drive)), "-")
}

// copyDir replaces the stand-in of a folder, whatever it is, by a copy. All
// folders above become real ones. The real folder is given without symbolic
// links.
func (o *overlay) copyDir(source string) error {
	if slices.ContainsFunc(o.copied, func(done string) bool { return within(source, done) }) {
		return nil
	}
	at := volume(source)
	rel, err := filepath.Rel(at, source)
	if err != nil {
		return err
	}
	for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if err := o.mirror(at); err != nil {
			return err
		}
		at = filepath.Join(at, part)
	}
	if err := o.fill(source, o.inside(source)); err != nil {
		var large *TooLargeError
		if errors.As(err, &large) {
			large.Dir = source
		}
		return err
	}
	o.copied = append(o.copied, source)
	return nil
}

// mirror makes the stand-in of a folder a real folder, with links to all it
// contains.
func (o *overlay) mirror(source string) error {
	place := o.inside(source)
	if info, err := os.Lstat(place); err == nil && info.IsDir() && source != volume(source) {
		return nil
	}
	if err := makeDir(place); err != nil {
		return err
	}
	entries, err := os.ReadDir(source)
	if err != nil && !errors.Is(err, fs.ErrPermission) {
		// What cannot be listed can still be entered by name.
		return err
	}
	for _, e := range entries {
		from, to := filepath.Join(source, e.Name()), filepath.Join(place, e.Name())
		if skipped(e.Name()) {
			continue
		}
		if err := symlink(from, to); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// symlink is os.Symlink with a way out for users of Windows, where not everybody
// may make links.
func symlink(target, name string) error { return linkError(os.Symlink(target, name), linksForbidden) }

func linkError(err error, forbidden func(error) bool) error {
	if err == nil || !forbidden(err) {
		return err
	}
	return fmt.Errorf("the copy to plan in needs symbolic links, which this account may not make. Switch on the Developer Mode "+
		"of Windows, or run in place with --in-place, which writes into the folder for the time of the run: %w", err)
}

// makeDir makes a folder, in place of a link if there is one.
func makeDir(path string) error {
	err := os.Mkdir(path, 0o700)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if info, err := os.Lstat(path); err != nil || info.IsDir() {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return os.Mkdir(path, 0o700)
}

// skipped names what must not come along: the state of earlier runs, which
// would turn what is to be created into updates, and .terraform, which knows
// the real backend. Terragrunt's cache has the same in it.
func skipped(name string) bool {
	return name == ".terraform" || name == ".terragrunt-cache" || name == ".git" || name == ".terraform.tfstate.lock.info" ||
		strings.HasPrefix(name, "terraform.tfstate")
}

// fill copies the content of a folder into its place. What is there already as
// a copy stays, links are replaced.
func (o *overlay) fill(from, to string) error {
	if err := makeDir(to); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if skipped(e.Name()) {
			continue
		}
		if err := o.copyEntry(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (o *overlay) copyEntry(from, to string) error {
	if within(o.top, from) {
		return nil // a module above the folder for temporary files
	}
	entry, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if entry.IsDir() {
		return o.fill(from, to)
	}
	if there, err := os.Lstat(to); err == nil {
		if there.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		if err := os.Remove(to); err != nil {
			return err
		}
	}
	info, err := os.Stat(from)
	if err != nil { // a link to nowhere stays one
		target, linkErr := os.Readlink(from)
		if linkErr != nil {
			return err
		}
		return symlink(target, to)
	}
	if info.IsDir() { // a link to a folder leads to the original
		target, err := filepath.EvalSymlinks(from)
		if err != nil {
			return err
		}
		return symlink(target, to)
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if o.left -= info.Size(); o.left < 0 {
		return &TooLargeError{Limit: o.max}
	}
	return copyFile(from, to, info.Mode().Perm()|0o200)
}

func copyFile(from, to string, mode fs.FileMode) error {
	in, err := os.Open(from) //nolint:gosec // a file of the user's module
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // in our folder
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("copy %s: %w", from, err)
	}
	return nil
}

func within(path, dir string) bool { return withinOn(runtime.GOOS, path, dir) }

// withinOn compares paths of a system. On Windows the case does not count: a
// module can be at c:\repo\mod where the working directory is C:\Repo.
func withinOn(system, path, dir string) bool {
	sep := "/"
	if system == "windows" {
		sep = `\`
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, sep)+sep)
}

// realPaths replaces paths in the overlay by those they stand for, in text and
// in JSON.
func (o *overlay) realPaths(data []byte) []byte {
	drive := filepath.VolumeName(o.root)
	replace := func(from, to string) {
		data = bytes.ReplaceAll(data, []byte(from), []byte(to))
		inJSON := func(s string) []byte {
			quoted, err := json.Marshal(s)
			if err != nil {
				return []byte(s)
			}
			return quoted[1 : len(quoted)-1]
		}
		data = bytes.ReplaceAll(data, inJSON(from), inJSON(to))
	}
	sep := string(filepath.Separator)
	for _, dir := range o.copied { // modules on other drives
		if other := filepath.VolumeName(dir); !strings.EqualFold(other, drive) {
			place := filepath.Join(o.top, driveFolder(other, drive))
			replace(place+sep, other+sep)
			replace(filepath.ToSlash(place)+"/", filepath.ToSlash(other)+"/")
		}
	}
	replace(o.top+sep, drive+sep)
	replace(filepath.ToSlash(o.top)+"/", filepath.ToSlash(drive)+"/")
	return data
}

// copyLocalModules copies the local modules outside the root module, once init
// has listed them in modules.json, and makes that file point at the copies.
// Until then nothing writes to them: init only reads, and providers run from
// plan on.
//
// During init such a module is reached through a link, which init resolves: it
// notes the real, absolute path, and a plan would run in the user's folder. The
// path put there instead is the relative one that a run in the source would have.
func (o *overlay) copyLocalModules(dataDir string) error {
	file := filepath.Join(dataDir, "modules", "modules.json")
	data, err := os.ReadFile(file) //nolint:gosec // our folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	manifest, err := graph.DecodeJSON(data)
	if err != nil {
		return fmt.Errorf("modules.json: %w", err)
	}
	doc, _ := manifest.(*graph.Dict)
	modules := doc.GetList("Modules")
	if modules == nil {
		return nil
	}
	for _, v := range modules.Items {
		module, _ := v.(*graph.Dict)
		text, ok := module.GetStr("Dir")
		if !ok {
			continue
		}
		dir := filepath.FromSlash(text)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(o.dir, dir)
		}
		if within(dir, dataDir) || within(dir, o.dir) {
			continue // downloaded, or copied with the root module
		}
		if rel, err := filepath.Rel(o.top, dir); err == nil && within(dir, o.top) {
			dir = filepath.Join(volume(o.root), rel)
		}
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return err
		}
		if err := o.copyDir(dir); err != nil {
			return err
		}
		rel, err := filepath.Rel(o.dir, o.inside(dir))
		if err != nil {
			return err
		}
		module.Set("Dir", graph.Str(filepath.ToSlash(rel)))
	}
	return os.WriteFile(file, graph.EncodeJSON(doc, graph.JSONFormat{Compact: true}), 0o600)
}
