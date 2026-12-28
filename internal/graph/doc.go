// Package graph is the data model the rest of gocasso works on, and the
// .tvg.json graph-file format.
//
// It works on the shapes the reference (TerraVision) uses, because the
// enrichment steps are a faithful port (project/planning/13, ID-1):
//
//   - [Graph]: node name to ordered list of node names, the "graphdict";
//   - [Value]: loosely typed metadata, with Python's str() and repr() forms
//     ([PyStr], [PyRepr]), which the reference searches for substrings;
//   - [Map], [Dict], [List], [Names]: containers with the order and the
//     reference semantics of Python's dict and list;
//   - [Address]: a real parser for node names, for new code;
//   - the reference's own name helpers ([NoModuleName], [ListOfParents]...),
//     quirks included, for ported code;
//   - [LoadFile] and [ExportJSON]: reading and writing graph files.
//
// It knows nothing about Terraform libraries, HCL, layout or rendering.
//
// Allowed imports from this module: none.
package graph
