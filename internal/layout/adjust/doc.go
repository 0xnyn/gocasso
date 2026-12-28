// Package adjust finishes the geometry that a layout engine returns. It is what
// the reference does with a gvpr script: captions in the corner their provider
// puts them, lines between networks from border to border, labels where nothing
// is under them, page furniture. It also routes the edges that the engine left
// out, or led through boxes they have nothing to do with.
//
// Everything is a pure function of a scene and a geometry.
//
// Allowed imports from this module: scene, layout.
package adjust
