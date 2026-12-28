// Package pyhcl2 reads HCL as python-hcl2 8.2.0 does, with the options that
// TerraVision 0.60 passes to it (helpers.load_hcl): blocks become lists of
// dicts, plain strings lose their quotes, and every other expression becomes
// its text, re-spaced, in "${...}".
//
// It is a port of that library and not a printer for the syntax tree of
// hashicorp/hcl, for two reasons. The enrichment steps search these texts, so
// they must match to the byte. And python-hcl2 accepts another language than
// Terraform: it rejects some valid files, which the reference then skips, and
// takes some invalid ones. Both follow from its grammar, so the parser here
// runs on the very tables that Lark generates from that grammar
// (tables_gen.go), with Lark's contextual lexer in front.
//
// The files follow the original: lexer.go is lark/lexer.py and hcl2.lark's
// terminals, parser.go is lark's LALR parser with hcl2/postlexer.py, and
// serialize.go is hcl2/transformer.py with hcl2/rules.
//
// python-hcl2 is Copyright (c) Amplify Education, Inc., and Lark Copyright (c)
// Erez Shinan, both under the MIT license.
//
// Allowed imports from this module: graph.
package pyhcl2
