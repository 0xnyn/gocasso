// Package scene is a diagram before it has been laid out: nested boxes with
// exact sizes and what is drawn in them, and the lines between them. It does
// not depend on a cloud provider, a layout engine or an output format.
//
// Subpackage build makes a Scene from a finished graph; text measures with the
// bundled font; label writes the texts.
//
// Units are points of 1/72 inch; y grows downwards. Everything in a Block or a
// node is relative to its top left corner.
//
// Allowed imports from this module: none.
package scene
