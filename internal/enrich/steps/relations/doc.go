// Package relations ports the enrichment steps that find and direct links:
// inject_data_source_nodes (step 4), add_relations (5), reverse_relations (14)
// and find_bidirectional_links (15).
//
// Where the reference iterates over a Python set, its order comes from the hash
// seed. Here such items keep the order in which they were found.
//
// Allowed imports: internal/enrich, internal/graph, internal/rules and
// internal/rules/model.
package relations
