package graph

import (
	"regexp"
	"strings"
)

// windowsPath matches an absolute path of Windows: C:\x, C:/x or \\server\share.
var windowsPath = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|\\\\)`)

// IsWindowsPath reports whether a path is an absolute one of Windows, on any system.
func IsWindowsPath(p string) bool { return windowsPath.MatchString(p) }

// SlashPath returns an absolute path of Windows with slashes, and any other as it
// is. The steps and [NormPath] take paths apart at slashes only, and Windows takes
// both, so every folder with code gets this form when it is read.
func SlashPath(p string) string {
	if IsWindowsPath(p) {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return p
}

// NormPath is os.path.normpath of a Unix path, whatever system this runs on: the
// paths in a tfdata.json come from Unix, and a backslash is an ordinary
// character there. Unlike filepath.Clean it keeps two leading slashes.
func NormPath(p string) string {
	if p == "" {
		return "."
	}
	root := ""
	switch {
	case strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///"):
		root = "//"
	case strings.HasPrefix(p, "/"):
		root = "/"
	}
	var parts []string
	for part := range strings.SplitSeq(p, "/") {
		switch {
		case part == "" || part == ".":
		case part != ".." || (root == "" && len(parts) == 0) || (len(parts) > 0 && parts[len(parts)-1] == ".."):
			parts = append(parts, part)
		case len(parts) > 0:
			parts = parts[:len(parts)-1]
		}
	}
	if len(parts) == 0 && root == "" {
		return "."
	}
	return root + strings.Join(parts, "/")
}
