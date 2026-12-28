// Package tfexec runs terraform or tofu on a root module and returns the plan
// and the graph, without changing the module's folder.
//
//	engine, err := tfexec.Select("auto", environ)
//	run, err := tfexec.Run(ctx, tfexec.Options{Engine: engine, Env: environ, Dir: dir})
//	defer run.Close()
//	// run.PlanJSON, run.GraphDOT
//
// It ports tf_initplan of the reference's tfwrapper.py, mockcreds.py, and the
// choice of the engine in helpers.py. Terraform runs in an overlay: a private
// copy of the module and of the local modules it calls, at the same place
// relative to everything else, with a file that replaces the backend.
//
// The package reads no environment variables of its own process and installs no
// signal handlers. Cancelling the context stops the engine and all providers.
//
// Allowed imports from this module: graph, ingest/dot, ingest/source/pyhcl2.
package tfexec
