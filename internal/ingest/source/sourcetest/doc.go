// Package sourcetest has the tests that compare package source with the
// reference on whole projects, and what the first enrichment steps make of the
// result. They are apart because source itself must not know of enrichment.
//
// Allowed imports from this module: source and the packages below it, graph,
// enrich, enrich/paritytest, enrich/steps/annot and enrich/steps/interp.
package sourcetest
