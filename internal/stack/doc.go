// Package stack makes one graph of several root modules that are planned apart,
// such as the units of a Terragrunt repository, with exact links between them.
//
//	st, err := stack.LoadTree(ctx, dir, opt)        // plans that exist
//	st, err := stack.LoadManifest(ctx, file, opt)   // the same, listed in a file
//	st, err := stack.PlanTerragrunt(ctx, dir, opt)  // plans them first
//	defer st.Close()
//	result, err := stack.Compile(ctx, st, stack.CompileOptions{Steps: steps})
//	// result.State is finished, like that of the enrichment pipeline.
//
// A link between units is a chain of three hops, each of which is written down
// somewhere: which resources of one unit use an input variable (the configuration
// in its plan), what feeds that variable (a [Wires]: Terragrunt's files, a
// terraform_remote_state data source, a mapping file), and what the output it
// names is made of (the configuration in the other plan). [Stack.Resolve]
// follows them. Where a hop is missing the link is one of a whole unit, never one
// to a resource that was guessed.
//
// Allowed imports from this module: graph, build, enrich, enrich/steps/annot,
// enrich/steps/pipeline, rules, rules/model, ingest and its packages. Tests also
// use enrich/paritytest and overlay.
package stack
