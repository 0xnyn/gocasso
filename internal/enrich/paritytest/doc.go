// Package paritytest runs enrichment steps against the golden cases: from the
// oracle's state after step N-1, a step must produce the oracle's state after
// step N. It is used by tests and by tools/parity, not by the product.
//
//	func TestAddRelations(t *testing.T) {
//		paritytest.RunStepParity(t, "add_relations")
//	}
//
// The comparison follows the rules in testdata/golden/README.md. All keys of
// the state are compared, also those that the reference left alone: links as
// multisets, everything else by exact value and type. Whether the order agrees
// as well is reported apart and does not fail a test.
//
// Allowed imports from this module: enrich, enrich/steps/pipeline, graph, rules.
package paritytest
