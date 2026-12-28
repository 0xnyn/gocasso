package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// What follows the name of a diagram in the names of the files saved next to it.
const (
	GraphEnding       = ".tvg.json"
	AnnotationsEnding = ".annotations.yml"
)

// signature begins an annotation file that gocasso saves with a diagram. The
// checksum of what comes after it tells whether somebody has edited the file.
const signature = "# Written by gocasso with the diagram of this name, and removed when that is drawn\n" +
	"# again without annotations. Once you edit it, it is yours and stays.\n# sha256: "

// maxSigned is the size of the largest annotation file that is looked at.
const maxSigned = 16 << 20

// SignAnnotations marks an annotation file as written by gocasso, for
// [DropAnnotations].
func SignAnnotations(yaml []byte) []byte {
	sum := sha256.Sum256(yaml)
	return append([]byte(signature+hex.EncodeToString(sum[:])+"\n"), yaml...)
}

// signed reports whether data is as SignAnnotations returned it.
func signed(data []byte) bool {
	rest, ok := bytes.CutPrefix(data, []byte(signature))
	if !ok {
		return false
	}
	sum, yaml, _ := bytes.Cut(rest, []byte("\n"))
	want := sha256.Sum256(yaml)
	return string(sum) == hex.EncodeToString(want[:])
}

// Redrawn is a diagram that was just written without an annotation file.
type Redrawn struct {
	// Dir is the folder of the output. Nothing outside it is touched.
	Dir *os.Root
	// Name is the name of the output in Dir, without an ending.
	Name string
	// Graph is set if its graph file was written, too.
	Graph bool
	// Used is the annotation file that the diagram was made with, or "".
	Used string
	// Recorded reports whether some content is on record as written by gocasso, for
	// files without a signature. It may be nil.
	Recorded func(data []byte) bool
}

// DropAnnotations removes the annotation file that an earlier run saved under the
// name of a diagram, as it does not belong to the new one. It removes only what
// gocasso wrote and nobody edited; for another file there is a warning.
//
// A file stays without a warning if the diagram was made with it, or if it belongs
// to a graph file that is still there from the earlier run.
func DropAnnotations(r Redrawn) (removed bool, warning string) {
	file := r.Name + AnnotationsEnding
	path := filepath.Join(r.Dir.Name(), file)
	info, err := r.Dir.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, ""
	}
	if err != nil {
		return false, fmt.Sprintf("cannot tell whether %s fits the new diagram: %v", path, err)
	}
	if r.Used != "" {
		used, err := os.Stat(r.Used)
		if there, err2 := os.Stat(path); err == nil && err2 == nil && os.SameFile(used, there) {
			return false, ""
		}
	}
	if !r.Graph {
		if _, err := r.Dir.Lstat(r.Name + GraphEnding); err == nil {
			return false, ""
		}
	}
	if !info.Mode().IsRegular() || !r.ours(file) {
		return false, path + " was not used for the new diagram and may not fit it; it was left as it is, because gocasso did not write it or it was edited since"
	}
	if err := r.Dir.Remove(file); err != nil {
		return false, fmt.Sprintf("%s is from an earlier diagram and could not be removed: %v", path, err)
	}
	return true, ""
}

func (r Redrawn) ours(file string) bool {
	f, err := r.Dir.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSigned+1))
	if err != nil || len(data) > maxSigned {
		return false
	}
	return signed(data) || r.Recorded != nil && r.Recorded(data)
}
