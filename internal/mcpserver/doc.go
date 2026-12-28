// Package mcpserver exposes the engine as MCP tools over stdio.
//
// It is the only package that imports the MCP SDK. Tools have the names,
// parameters and results of TerraVision's server. Nothing is shared between
// calls except the output folder and the list of files written to it.
//
// Allowed imports from this module: assets/skill, enrich, enrich/steps/annot
// (to check and apply flows, labels and attributes that are arguments rather
// than files), engine, graph, rules, validate, version.
package mcpserver
