// Package overlaytest makes finished states out of edited plans, for tests of
// overlays: no golden case has a plan that deletes or replaces anything. The
// plans are in testdata/overlay/plans. It is not part of the product.
//
// Its own tests check package overlay on them, from the plan to the marks on
// the nodes. They are here since package overlay may not import the pipeline.
//
// Allowed imports from this module: build, enrich, enrich/steps/pipeline,
// enrich/paritytest, graph, overlay, overlay/redact.
package overlaytest
