// Package build turns a plan and Terraform's graph into the base graph: one
// node per resource instance, with the attributes of the plan, and the links
// between them. It ports tf_makegraph of the reference's tfwrapper.py and what
// belongs to it. Enrichment starts from the result.
//
//	st, err := build.New(build.Input{Plan: p, Graph: g, CodePath: dir})
//	err = build.MakeGraph(st)
//	err = build.AddSource(st, parsed.TFData) // of source.Read
//
// [DebugDump] writes the state as the reference's --debug does.
//
// Allowed imports from this module: graph, enrich, enrich/steps/relations,
// rules, ingest/plan. Tests also use ingest and enrich/paritytest.
package build
