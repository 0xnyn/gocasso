// Package getter fetches Terraform modules and whole configurations: from git,
// from a Terraform registry, or as an archive over HTTP. It is a port of
// TerraVision's gitlibs.py on the standard library and the git program.
//
// Modules are kept in a cache folder and never refreshed. The name of a folder
// there is the source, made safe, and then ";call;", the name of the module
// call. Later stages read the name of the call from the path.
//
// What differs from the original, always so that a run succeeds or fails sooner
// where the original stops with an error, is marked "Differs from upstream".
//
// Allowed imports from this module: graph.
package getter
