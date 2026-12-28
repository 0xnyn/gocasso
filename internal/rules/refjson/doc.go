// Package refjson converts between the Go rule tables and the JSON that
// tools/oracle/dumpconfig.py writes from the reference. It serves the
// generator (tools/rulesgen) and the test that compares the two; the product
// does not use it.
//
// Decoding is strict: a key without a field, a missing key, or a value that
// its field could not give back exactly is an error. Encoding reproduces the
// dump's bytes.
//
// A field's ref tag is the JSON key followed by options:
//
//	@key       the field is the key of a dictionary entry
//	@value     the field is the whole value of a dictionary entry
//	-          the field is not in the JSON
//	optional   a nil or zero field means that the key is absent
//	null       an empty string stands for null
//	dict       a slice stands for an object, one element per key
//	onekey     a slice stands for a list of objects with one key each
//	tuple      with dict: the values are lists, one item per field
//	set        a slice stands for {"$set": [...]}
//	sorted     the keys of the object are sorted by name
//	plain      in model.Tables: the constant has no provider prefix
//
// Allowed imports from this module: rules/model, icons.
package refjson
