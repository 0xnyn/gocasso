// Package layout defines the interface that layout engines implement and the
// geometry they return.
//
// Engines live in subpackages: layered is our own and the default, dot runs an
// installed Graphviz. Only with build tags there are also elk, and graphviz, the
// same algorithm as the reference compiled to WebAssembly. They
// place boxes and route lines; subpackage adjust does the rest: routes that no
// engine found or that cross what they should not, captions, labels and page
// furniture. No type of a layout library leaves its package.
//
// Allowed imports from this module: scene.
package layout
