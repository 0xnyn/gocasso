// Package hclexpr finds what an HCL expression refers to, and which part of it.
//
//	e, err := hclexpr.FromValue(v) // a value as package pyhcl2 returns it
//	refs := e.Select(hclexpr.Path{hclexpr.Attr("vpc_id")}, nil)
//
// Package pyhcl2 gives expressions as text, spaced in one way and without
// comments. This package parses that text again. It evaluates nothing: it knows
// the structure of object and list literals, of for expressions, and of those
// functions that pass their arguments on, such as merge and try. So it can tell
// that of {a = x.id, b = y.id} the part "a" comes from x alone. Where it cannot
// tell, the result has every reference that may be meant, never fewer.
//
// Allowed imports from this module: graph.
package hclexpr
