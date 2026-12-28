//go:build !unix

package mcpserver

import "io/fs"

// hardLinked cannot tell here: the standard library does not count the names of
// a file on Windows.
func hardLinked(fs.FileInfo) bool { return false }
