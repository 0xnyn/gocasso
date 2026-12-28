// Package dot reads Graphviz DOT, as terraform graph and tofu graph write it,
// without Graphviz.
//
// The reference converts the DOT with "dot -Txdot_json" and works on the
// result, whose object numbers and edge order decide the order of links in the
// base graph. [Read] gives the same document. It is tested against the real
// dot; see dot_test.go.
//
//   - [Parse] reads DOT into a [Graph], with cgraph's rules for attributes,
//     subgraphs and strict graphs. Anything it does not know is an error.
//   - [Graph.JSON] numbers the objects and edges as Graphviz does.
//   - [ResourceGraph] turns the full graph of "graph -type=plan", the only one
//     OpenTofu has, into the one between resources that Terraform prints.
//
// Allowed imports from this module: graph.
package dot
