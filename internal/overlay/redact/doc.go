// Package redact takes secrets out of resource attributes before they are
// shown. It knows three kinds:
//
//   - what Terraform marks: after_sensitive in a plan, sensitive_values and
//     sensitive_attributes in a state, variables and outputs with sensitive set;
//   - attributes whose name says that they hold a secret, and start-up scripts;
//   - copies of a marked value elsewhere, also inside JSON, base64 and gzip, and
//     in the keys of maps.
//
// The rules prefer hiding too much to showing a secret. They cannot recognise a
// secret that Terraform does not mark and whose name and form say nothing.
//
// That is the standard mode. In strict mode nothing has to be recognised: everything
// is hidden except the names in the code and a short list of kinds of values, see
// [Names] and structural.go.
//
// Allowed imports from this module: graph.
package redact
