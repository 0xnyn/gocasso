// Package label writes the texts of a diagram: what a resource is called on its
// card, what a box is called, and the address range behind a network's name.
//
// It is a faithful port of the reference's label functions (helpers.py:
// pretty_name, node_label, get_cidr_label and what they use), tested against
// them for every node of every golden case and graph file. Texts are plain:
// the escaping that Graphviz needed is left to the renderers.
//
// Allowed imports from this module: enrich, graph, rules, rules/model.
package label
