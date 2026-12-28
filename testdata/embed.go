// Package testdata embeds the example graphs, so that the tests and the agent
// skill that ships in the binary use the same copy.
//
// The graphs and annotations are TerraVision's, unchanged; see graphs/README.md.
//
// Allowed imports from this module: none.
package testdata

import "embed"

//go:embed graphs/gallery/*.tvg.json graphs/patterns/*.tvg.json render/annotations/*.annotations.yml
var examples embed.FS

// Examples returns the graphs in graphs/gallery and graphs/patterns, and the
// annotation files of the gallery in render/annotations.
func Examples() embed.FS { return examples }
