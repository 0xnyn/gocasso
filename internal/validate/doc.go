// Package validate checks graph files and annotation files, and reports every
// problem found rather than the first.
//
// [Graph] is a port of validate_graph.py from the reference's agent skill: the
// same rules, in the same order, with the same texts. Annotation files are not
// checked yet.
//
// The rule tables are generated from that script (tools/parity/pyref tables), so
// the package needs no provider rules.
//
// Allowed imports from this module: graph, annotate.
package validate
