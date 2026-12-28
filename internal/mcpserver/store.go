package mcpserver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/engine"
)

// errNotOurs is returned for any path that is not on record. It is the same
// whether or not the file exists, so it tells nothing about other files.
var errNotOurs = errors.New("not a file that gocasso made; pass a path from the files of a diagram result")

// maxFileBytes limits what diagram_file returns.
const maxFileBytes = 20 << 20

// store writes to the output folder and knows which files in it are ours. That
// record, not the folder or the extension, decides what may be read back,
// opened or replaced.
//
// The record is kept in a folder of its own, outside the output folder, so it
// survives a restart, and a file that comes with a project cannot add to it. It
// has one file for each diagram.
type store struct {
	dir   string // absolute, without symbolic links
	root  *os.Root
	index string // "" keeps the record in memory
	log   *slog.Logger

	mu      sync.Mutex
	memory  map[string]record // by base name
	claimed map[string]bool   // base names that a running call will write
}

// record maps the names of a diagram's files to the SHA-256 of their content.
type record map[string]string

// newStore opens the output folder, and makes it if necessary. index is the
// folder for the records of all output folders, or "".
func newStore(dir, index string, log *slog.Logger) (*store, error) {
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return nil, fmt.Errorf("output path is not a directory: %s", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // diagrams are not secret
		return nil, fmt.Errorf("output folder: %w", err)
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("output folder: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("output folder: %w", err)
	}
	s := &store{dir: dir, root: root, log: log, memory: map[string]record{}, claimed: map[string]bool{}}
	if index != "" {
		sum := sha256.Sum256([]byte(dir))
		s.index = filepath.Join(index, hex.EncodeToString(sum[:8]))
		if err := os.MkdirAll(s.index, 0o700); err != nil {
			log.Warn("diagrams of this session cannot be opened after a restart", "err", err)
			s.index = ""
		}
	}
	return s, nil
}

func (s *store) close() error { return s.root.Close() }

// endings are what follows the base name of an output file.
func endings() []string {
	return []string{
		graphEnding, annotationsEnding, ".drawio", ".html", ".png", ".svg", ".pdf",
		".jpeg", ".jpg", ".tiff", ".tif", ".gif",
	}
}

const (
	graphEnding       = engine.GraphEnding
	annotationsEnding = engine.AnnotationsEnding
)

var (
	badInName = regexp.MustCompile(`[\x00-\x1f\x7f<>:"|?*]+`)
	// deviceName matches names that Windows reserves, with any extension.
	deviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)
)

// baseName is the name to write, from the name or path that was asked for.
// Assistants think in paths, so a path is reduced to its last part, and an
// extension that gocasso adds itself is dropped.
func baseName(outfile string) (string, error) {
	name := strings.TrimSpace(outfile)
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	for _, ending := range append(endings(), ".json", ".dot") {
		if len(name) > len(ending) && strings.HasSuffix(strings.ToLower(name), ending) {
			name = name[:len(name)-len(ending)]
			break
		}
	}
	name = badInName.ReplaceAllString(name, "_")
	for len(name) > 100 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	name = strings.TrimRight(name, ". ")
	if name == "" || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("outfile must name a file, such as 'architecture': %q", outfile)
	}
	if deviceName.MatchString(name) {
		name = "_" + name
	}
	return name, nil
}

// claim is the right to write the files of one diagram.
type claim struct {
	s *store
	// base is the name without endings.
	base string
	// keep is a file that is there and stays as it is: the source, if it has the
	// name of the graph file to write. "" is none.
	keep string
	// skipped says that the name asked for was not used, because of files that
	// are not ours or were changed.
	skipped bool
	lock    string
}

// staleLock is the age at which a lock is taken to be left over from a crash. A
// live one is younger than a call may take by default.
const staleLock = 30 * time.Minute

// claim finds the name for a diagram: the one asked for, or that with a number.
// A name is free if no file with one of the endings exists. With replace, it is
// also free if all of those are ours and unchanged. So a diagram drawn again
// takes the place of the old one, but work of the user is never lost.
//
// source is the path the diagram is made from, or "".
func (s *store) claim(name string, endings []string, replace bool, source string) (*claim, error) {
	for n := 1; n <= 10_000; n++ {
		base := name
		if n > 1 {
			base = fmt.Sprintf("%s-%d", name, n)
		}
		c := &claim{s: s, base: base, skipped: n > 1}
		if source != "" && source == s.path(base+graphEnding) {
			c.keep = base + graphEnding
		}
		if !s.lock(c) {
			continue
		}
		if s.free(c, endings, replace) {
			return c, nil
		}
		c.release()
	}
	return nil, fmt.Errorf("the output folder has too many files named %s", name)
}

func (s *store) free(c *claim, endings []string, replace bool) bool {
	known := s.load(c.base)
	if !replace && slices.Contains(endings, graphEnding) && !slices.Contains(endings, annotationsEnding) {
		// Left from another graph of this name, and nothing may be removed.
		endings = append(slices.Clone(endings), annotationsEnding)
	}
	for _, ending := range endings {
		file := c.base + ending
		if _, err := s.root.Lstat(file); errors.Is(err, fs.ErrNotExist) || file == c.keep {
			continue
		}
		if !replace || !s.unchanged(file, known[file]) {
			return false
		}
	}
	return true
}

// lock keeps other calls away from a base name, also those of other servers
// with the same output folder.
func (s *store) lock(c *claim) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.claimed[c.base] {
		return false
	}
	if s.index != "" {
		c.lock = filepath.Join(s.index, c.base+".lock")
		if info, err := os.Stat(c.lock); err == nil && time.Since(info.ModTime()) > staleLock {
			_ = os.Remove(c.lock)
		}
		f, err := os.OpenFile(c.lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		switch {
		case errors.Is(err, fs.ErrExist):
			return false
		case err != nil:
			s.log.Warn("no lock for the output files", "err", err)
			c.lock = ""
		default:
			_ = f.Close()
		}
	}
	s.claimed[c.base] = true
	return true
}

// release ends a claim. Only the first call has an effect.
func (c *claim) release() {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	if !c.s.claimed[c.base] {
		return
	}
	delete(c.s.claimed, c.base)
	if c.lock != "" {
		_ = os.Remove(c.lock)
	}
}

func (s *store) path(file string) string { return filepath.Join(s.dir, file) }

// write puts the files in place, by ending. All are written under temporary
// names first, so a full disk changes nothing. The claim's kept file, if any, is
// put on record as it is.
func (c *claim) write(files map[string][]byte) (err error) {
	s := c.s
	known := s.load(c.base)
	temps := map[string]string{}
	defer func() {
		for _, temp := range temps {
			_ = s.root.Remove(temp)
		}
	}()
	names := slices.Sorted(maps.Keys(files))
	for _, ending := range names {
		temp := ".gocasso-" + rand.Text()
		f, err := s.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return fmt.Errorf("write %s: %w", s.path(c.base+ending), err)
		}
		temps[ending] = temp
		_, err = f.Write(files[ending])
		if err = errors.Join(err, f.Close()); err != nil {
			return fmt.Errorf("write %s: %w", s.path(c.base+ending), err)
		}
	}
	written := record{}
	defer func() { // also what was written before an error is ours
		if len(written) > 0 {
			s.save(c.base, written)
		}
	}()
	for _, ending := range names {
		file := c.base + ending
		if err := s.place(temps[ending], file, known[file]); err != nil {
			return fmt.Errorf("write %s: %w", s.path(file), err)
		}
		written[file] = hash(files[ending])
	}
	if c.keep != "" {
		if sum, err := s.sum(c.keep); err == nil {
			written[c.keep] = sum
		}
	}
	return nil
}

// dropAnnotations removes the annotation file of an earlier diagram with the name
// of the claim, after a new one was written without; see [engine.DropAnnotations].
// graph says whether the graph file is new, and used is the annotation file that
// the diagram was made with, or "".
func (c *claim) dropAnnotations(graph bool, used string) (warning string) {
	s, file := c.s, c.base+annotationsEnding
	known := s.load(c.base)[file]
	removed, warning := engine.DropAnnotations(engine.Redrawn{
		Dir: s.root, Name: c.base, Graph: graph, Used: used,
		Recorded: func(data []byte) bool { return known != "" && hash(data) == known },
	})
	if removed {
		s.log.Info("removed the annotations of an earlier diagram", "file", s.path(file))
		s.change(c.base, func(r record) { delete(r, file) })
	}
	return warning
}

// place gives a finished file its name. It replaces only the file that known
// describes.
func (s *store) place(temp, file, known string) error {
	if _, err := s.root.Lstat(file); err == nil {
		if !s.unchanged(file, known) {
			return errors.New("it was changed while the diagram was drawn; try again")
		}
		return s.root.Rename(temp, file)
	}
	// Unlike a rename, a link fails if the file has appeared in the meantime.
	err := s.root.Link(temp, file)
	if err == nil {
		// Remove the first name now: a file with two names is not opened.
		return s.root.Remove(temp)
	}
	if errors.Is(err, fs.ErrExist) {
		return errors.New("it appeared while the diagram was drawn; try again")
	}
	return s.root.Rename(temp, file) // no links on this file system
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *store) unchanged(file, known string) bool {
	sum, err := s.sum(file)
	return err == nil && known != "" && sum == known
}

func (s *store) sum(file string) (string, error) {
	f, err := s.open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// load returns the record of a diagram, empty if there is none. The file wins
// over memory: another server may have written since.
func (s *store) load(base string) record {
	if s.index != "" {
		data, err := os.ReadFile(filepath.Join(s.index, base+".json")) //nolint:gosec // our own folder, and base has no separators
		if err == nil {
			var r record
			if err = json.Unmarshal(data, &r); err == nil && r != nil {
				return r
			}
		}
		if !errors.Is(err, fs.ErrNotExist) {
			s.log.Warn("cannot read the record of a diagram", "err", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.memory[base])
}

// save adds files to the record of a diagram. The caller has a claim on it.
func (s *store) save(base string, files record) {
	s.change(base, func(r record) { maps.Copy(r, files) })
}

// change edits the record of a diagram. The caller has a claim on it.
func (s *store) change(base string, edit func(record)) {
	r := s.load(base)
	if r == nil {
		r = record{}
	}
	edit(r)
	s.mu.Lock()
	s.memory[base] = r
	s.mu.Unlock()
	if s.index == "" {
		return
	}
	data, err := json.Marshal(r)
	if err == nil {
		file := filepath.Join(s.index, base+".json")
		temp := file + ".new" // one writer at a time: it has the claim
		if err = os.WriteFile(temp, data, 0o600); err == nil {
			err = os.Rename(temp, file)
		}
	}
	if err != nil {
		s.log.Warn("this diagram cannot be opened after a restart", "err", err)
	}
}

// resolve is the one rule for paths of diagram files in requests: a relative one
// starts from the output folder, and the file must be directly in that folder,
// whatever .. and links the path goes through. It returns the absolute path as a
// result has it. The file itself may still be missing, foreign or a link: see
// lookup and open.
func (s *store) resolve(path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = s.dir + string(filepath.Separator) + path // not Join, which takes out .. without a look at links
	}
	dir, file := filepath.Split(path)
	if !strings.EqualFold(filepath.VolumeName(dir), filepath.VolumeName(s.dir)) {
		return "", errNotOurs // without a look: on Windows that would log in to another computer
	}
	there, err := os.Stat(dir)
	if err != nil {
		return "", errNotOurs
	}
	here, err := s.root.Stat(".")
	if err != nil || !os.SameFile(here, there) {
		return "", errNotOurs
	}
	return s.path(file), nil
}

// lookup finds the record of a file by any path that [store.resolve] takes. The
// name is all that is used of the path from here on.
func (s *store) lookup(path string) (file, sum string, err error) {
	path, err = s.resolve(path)
	if err != nil {
		return "", "", err
	}
	file = filepath.Base(path)
	for _, ending := range endings() {
		if base, ok := strings.CutSuffix(file, ending); ok && base != "" {
			if sum := s.load(base)[file]; sum != "" {
				return file, sum, nil
			}
		}
	}
	return "", "", errNotOurs
}

// open opens a regular file. It refuses a link, also one that takes the file's
// place between the two looks at it.
func (s *store) open(file string) (*os.File, error) {
	before, err := s.root.Lstat(file)
	if err != nil || !before.Mode().IsRegular() {
		return nil, errNotOurs
	}
	f, err := s.root.Open(file)
	if err != nil {
		return nil, errNotOurs
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, errNotOurs
	}
	return f, nil
}

// read returns the content of a file of ours, exactly as it was written.
func (s *store) read(path string) ([]byte, error) {
	file, known, err := s.lookup(path)
	if err != nil {
		return nil, err
	}
	f, err := s.open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", file, maxFileBytes>>20)
	}
	if hash(data) != known {
		return nil, fmt.Errorf("%s has changed since gocasso wrote it; open the file itself, or draw the diagram again", file)
	}
	return data, nil
}

// checkOpen says whether a path may be shown on the desktop. The user may have
// edited the file, in draw.io for example, but it must still be a plain file.
func (s *store) checkOpen(path string) error {
	file, known, err := s.lookup(path)
	if err != nil {
		return err
	}
	f, err := s.open(file)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err = errors.Join(err, f.Close()); err != nil {
		return errNotOurs
	}
	if hardLinked(info) && !s.unchanged(file, known) {
		return errNotOurs
	}
	return nil
}
