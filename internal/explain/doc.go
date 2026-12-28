// Package explain answers why a node or an arrow is in a diagram, and what
// became of one that is not. See project/internals/explain.md.
//
//	report, err := explain.Trace(ctx, st, env) // in place of pipeline.Run
//	found, err := report.Explain("aws_lb.main")
//	for _, e := range found {
//		fmt.Print(e.Text())
//	}
//
// [Trace] runs the enrichment steps and compares the graph after each with the
// one before. The steps themselves know nothing of it, so what it reports is
// what happened, not what a step says it does. Two steps are run in parts: the
// one with the provider's handlers, an operation at a time, and the one with
// annotations, the automatic ones before the user's.
//
// Allowed imports from this module: enrich, enrich/steps/pipeline, graph, rules,
// rules/model.
package explain
