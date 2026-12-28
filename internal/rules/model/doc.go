// Package model holds the types of the provider rule tables. It is separate
// from package rules so that the provider packages can use the types and rules
// can use the provider packages; import rules, which re-exports what a user of
// the tables needs.
//
// Every collection is a slice in the reference's order, including those that
// are dictionaries there: [Pair] and the types like it are one dictionary
// entry. No table is a Go map, so none loses its order. Each field says
// whether its order means anything.
//
// The ref tags name the reference's constant, for package refjson. The field
// comments are the "purpose" texts of docs/reference/rules.md.
//
// Allowed imports from this module: none.
package model
