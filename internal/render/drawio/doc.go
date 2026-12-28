// Package drawio writes a laid-out scene as an uncompressed draw.io file with
// native cloud shapes, nested containers and lines that stay connected.
//
// It reads the scene rather than drawing on a render.Canvas, because a draw.io
// file is a tree of objects that people go on editing: a subnet is a child of
// its VPC, a line knows the two resources it joins, and a badge moves with its
// resource. The shape tables are in package icons.
//
// Allowed imports from this module: render, graph, scene, layout, style, icons;
// tests also engine and engine/enginetest.
package drawio
