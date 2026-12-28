// Package interp ports the first two enrichment steps, interpreter.py and
// plan_resolver.py of the reference: prefix_module_names, which names the
// resources in module folders after the module calls, and
// resolve_all_variables, which joins the plan's nodes to their HCL blocks and
// substitutes variables, locals, data sources and module outputs in them as
// text. There is no expression evaluator behind it, only search and replace;
// what comes out is what later steps search for references.
//
// It is a faithful port, mistakes included (project/planning/13, ID-1). With it, a
// recorded tfdata.json replays exactly as in the reference. Search for
// "Upstream quirk" to find what is wrong on purpose.
//
// Where Python raises, the step returns a [PythonError], and where the
// reference ends the program an [ExitError]. A tfdata key that is present but
// None is taken for absent, which only changes the text of such an error.
//
// Allowed imports from this module: enrich, graph.
package interp
