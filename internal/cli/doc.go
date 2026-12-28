// Package cli defines the gocasso command line: commands, flags and output.
//
// It is the only package that prints. Data goes to stdout and everything else,
// including usage after a mistake, goes to stderr, so output can be piped.
//
// Allowed imports from this module: engine, mcpserver, validate, graph (for
// graph files, which need no pipeline), icons, version. The Cobra library is imported here and in tools/docgen only.
package cli
