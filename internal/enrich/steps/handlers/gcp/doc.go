// Package gcphandlers ports the reference's resource_handlers_gcp.py: what step
// 3 does for GCP, the function that the GCP handler entries of step 10 name, and
// the names of region and zone boxes. [Register] puts them in a registry;
// nothing else is exported. Load balancers are grouped by the handler table
// alone.
//
// Unless a comment says otherwise, a function does what the Python function of
// the same name does, quirks included.
//
// Allowed imports from this module: enrich, enrich/steps/handlers, graph, rules,
// rules/model.
package gcphandlers
