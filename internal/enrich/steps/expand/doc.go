// Package expand ports the enrichment steps that draw one resource several
// times: detect_and_set_counts (09), create_multiple_resources (12) and
// cleanup_cross_subnet_connections (13) of the reference's graphmaker.py.
//
// A resource with a count, or one that spans subnets or zones, becomes the
// numbered copies "name~1", "name~2"... The steps are a faithful port, bugs
// included (project/planning/13, ID-1); each reproduced bug is marked "Upstream
// quirk".
//
// Allowed imports from this module: enrich, graph, rules, rules/model.
package expand
