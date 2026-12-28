// Package source reads Terraform source for what a plan does not carry: the
// expressions behind the values, the modules, and the comments. It is a port of
// TerraVision's fileparser.py and yields the same tfdata keys, which the first
// enrichment steps search as text (project/planning/13, ID-1).
//
// [Read] is the entry point. HCL is parsed by package pyhcl2, modules are
// fetched by package getter. Search for "Upstream quirk" to find what is wrong
// on purpose, and for "Differs from upstream" for the opposite.
//
// Allowed imports from this module: graph, and the packages below this one.
package source
