// Package terragrunt plans Terragrunt configurations, a single unit or a folder
// of units, and merges the plans and graphs of the units into one. It ports the
// reference's tgwrapper.py.
//
//	found, err := terragrunt.Detect(dir)
//	run, err := terragrunt.Run(ctx, found, options)
//	defer run.Close()
//	st, err := build.New(build.Input{Plan: run.Plan, Graph: run.Graph, CodePath: run.CodePath, Terragrunt: true})
//	err = build.MakeGraph(st)
//	run.InjectDependencies(st.Graph)
//
// Units are planned one after the other, in copies: like package tfexec it does
// not write to the user's folders.
//
// Allowed imports from this module: graph, ingest/dot, ingest/plan,
// ingest/source/pyhcl2, ingest/tfexec.
package terragrunt
