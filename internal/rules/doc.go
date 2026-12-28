// Package rules gives access to the provider rule tables: what is grouped,
// merged, hidden, relinked and renamed for AWS, Azure and Google Cloud, and the
// handler entries that rearrange the graph.
//
// The tables are data ported from TerraVision and checked against it
// (project/planning/13-implementation-decisions.md, ID-3). They are generated:
// tools/oracle/dumpconfig.py dumps the reference to testdata/rules/reference,
// and tools/rulesgen turns that into the tables*_gen.go files here, under aws,
// azure and gcp, and in internal/icons, and into docs/reference/rules.md.
//
// Nothing here is a package-level variable. Each accessor builds a new value,
// so get the tables once per run and pass them on.
//
// Allowed imports from this module: rules/model, rules/aws, rules/azure,
// rules/gcp, icons.
package rules

//go:generate go run -tags rulesgen ../../tools/rulesgen -root ../..
