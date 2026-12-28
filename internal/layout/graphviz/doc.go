// Package graphviz adapts Graphviz to the layout interface.
//
// It is the only package that imports that engine, and empty unless the program is
// built with the tag graphvizwasm: Graphviz 12.1.2 is under the EPL-1.0.
//
// Allowed imports from this module: scene, layout, layout/dot.
package graphviz
