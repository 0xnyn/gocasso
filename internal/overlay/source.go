package overlay

import (
	"bufio"
	"bytes"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Locator finds the resource whose block is at a line of a source file. It
// reports false if there is none.
type Locator func(file string, line int) (address string, match Match, ok bool)

// SourceLocator looks into Terraform files. Files are searched for in the
// folders in turn. root is the one with the root module, or "" if that is not
// known: resources in its own files are not in a module, those of all other
// files may be in any.
func SourceLocator(root string, others ...string) Locator {
	return func(file string, line int) (string, Match, bool) {
		if line <= 0 || !isSource(file) {
			return "", ByName, false
		}
		for i, dir := range append([]string{root}, others...) {
			if dir == "" {
				continue
			}
			name, ok := inside(dir, file)
			if !ok {
				continue
			}
			data, err := fs.ReadFile(os.DirFS(dir), name)
			if err != nil {
				continue
			}
			address := blockAt(data, line)
			if i == 0 && path.Dir(name) == "." {
				return address, ByResource, address != ""
			}
			return address, ByName, address != ""
		}
		return "", ByName, false
	}
}

// inside returns the path of a file relative to a folder, if it is in there.
func inside(dir, file string) (string, bool) {
	if abs := filepath.FromSlash(file); filepath.IsAbs(abs) {
		full, err := filepath.Abs(dir)
		if err != nil {
			return "", false
		}
		rel, err := filepath.Rel(full, abs)
		if err != nil {
			return "", false
		}
		file = filepath.ToSlash(rel)
	}
	if !strings.Contains(file, "/") { // a scan made on Windows, wherever it is read
		file = strings.ReplaceAll(file, `\`, "/")
	}
	file = path.Clean(file)
	return file, fs.ValidPath(file)
}

func isSource(file string) bool {
	return strings.HasSuffix(file, ".tf") || strings.HasSuffix(file, ".tofu")
}

// filePath is the path in a file URI or a relative one.
func filePath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	switch u.Scheme {
	case "file":
		p := u.Path
		if len(p) > 2 && p[0] == '/' && p[2] == ':' {
			p = p[1:] // file:///C:/x
		}
		return p
	case "":
		return u.Path
	}
	return uri
}

var blockHead = regexp.MustCompile(`^\s*(resource|data)\s+"?([A-Za-z0-9_-]+)"?\s+"?([A-Za-z0-9_-]+)"?\s*\{`)

// blockAt returns the address of the resource block around a line, going by
// how terraform fmt lays code out: a block ends with a brace at the margin.
func blockAt(data []byte, line int) string {
	address := ""
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		if m := blockHead.FindStringSubmatch(lines.Text()); m != nil {
			address = m[2] + "." + m[3]
			if m[1] == "data" {
				address = "data." + address
			}
		}
		if n == line {
			return address
		}
		if strings.HasPrefix(lines.Text(), "}") {
			address = ""
		}
	}
	return ""
}
