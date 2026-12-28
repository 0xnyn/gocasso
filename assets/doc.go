// Package assets embeds the files under assets/ that ship in the binary. It
// exists because go:embed cannot reach a parent directory; use it through
// internal/icons.
//
// The icons belong to their vendors and are not covered by gocasso's licence:
// see THIRD_PARTY_NOTICES.md. Building with the noicons tag leaves them out.
//
// Allowed imports from this module: none.
package assets
