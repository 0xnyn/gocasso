// Package bench measures the enrichment pipeline and rendering, on the largest
// golden cases and on made-up plans of any size. project/performance.md
// has the results and the budget. It is not part of the product.
//
//	go test ./internal/bench -run '^$' -bench Pipeline/500 -benchtime 1x -benchmem
//
// Run one benchmark at a time: the large ones need gigabytes and minutes. Those
// of 5,000 resources need GOCASSO_BENCH_LARGE=1 as well.
//
// Allowed imports from this module: build, engine, enrich, enrich/paritytest,
// enrich/steps/pipeline, explain, graph.
package bench
