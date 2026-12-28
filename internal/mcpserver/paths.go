package mcpserver

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// resolver turns the paths in arguments into absolute ones. They start from the
// directory in which the server was launched, whatever the output folder is.
type resolver struct{ launch, home string }

// file resolves a path. "" stays "".
func (r resolver) file(name string) string {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return ""
	case r.home != "" && (name == "~" || strings.HasPrefix(name, "~/") || strings.HasPrefix(name, `~\`)):
		return filepath.Join(r.home, name[1:])
	case filepath.IsAbs(name):
		return filepath.Clean(name)
	}
	return filepath.Join(r.launch, name)
}

// remote matches what cannot be a local path: a URL, git@host:path, git::...,
// or a host name before the first slash.
var remote = regexp.MustCompile(`^([a-z0-9+.-]+://|[A-Za-z0-9]+::|[\w.-]+@[\w.-]+:|[a-z0-9-]+(\.[a-z0-9-]+)+/)`)

// source resolves the source of a diagram, which may also be a Git URL. A
// folder that exists is never taken for a URL.
func (r resolver) source(name string) string {
	name = strings.TrimSpace(name)
	path := r.file(name)
	if remote.MatchString(name) {
		if _, err := os.Stat(path); err != nil {
			return name
		}
		return path
	}
	// A path of a repository can go on with //folder?ref=x, which is no path.
	if i := strings.IndexAny(name, "?"); i >= 0 || strings.LastIndex(name, "//") > 0 {
		if _, err := os.Stat(path); err != nil {
			if j := strings.LastIndex(name, "//"); j > 0 {
				i = j
			}
			return r.file(name[:i]) + name[i:]
		}
	}
	return path
}
