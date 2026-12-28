// Package handlers ports the reference's resource handlers: the three pipeline
// steps that run them, the seventeen generic operations they are configured
// with, and the registry through which each provider supplies its own functions.
//
//   - [Registry] maps a provider to its functions, by their upstream names.
//   - [NewSteps] makes steps 3, 10 and 16 from a registry.
//   - [ApplyTransformations] runs the operations of a handler entry. Each
//     operation is also a Go function, such as [ExpandSharedChildren].
//   - [Raise] and [Guard] stand in for Python's exceptions.
//
// The AWS functions are in subpackage aws. README.md explains how to add a
// provider.
//
// Allowed imports from this module: enrich, graph, rules, rules/model.
package handlers
