// Package render draws a laid-out scene. It holds what the formats share: the
// interface of a format, and the walk that turns scene and geometry into a few
// kinds of shape, so that SVG, PNG and PDF cannot drift apart.
//
// Formats live in subpackages. A format that draws shapes implements [Canvas]
// and calls [Draw]; one with its own idea of nodes and containers, such as
// draw.io, reads the scene and geometry itself.
//
// Allowed imports from this module: scene, layout.
package render
