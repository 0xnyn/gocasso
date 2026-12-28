// Package enrich turns the base graph into the final one, in the eighteen steps
// of the reference's _enrich_graph_data (project/planning/13, ID-1). README.md
// explains how to port a step and prove it.
//
//   - [State] is what the steps work on: the reference's tfdata dict, with a
//     field for each key that steps use and [State.Extras] for the rest.
//   - [Step] is one step. It changes the State in place and reads its rules and
//     options from [Env].
//   - [StepInfo] describes one step. Package steps/pipeline lists all of them in
//     order and runs them; a step that is not ported has no Run function, and
//     running it returns [ErrNotImplemented].
//   - [Corrections] says which mistakes of the reference are corrected on the
//     way; none unless [Options] asks for it.
//   - [Finish] and [Export] are what follows the last step.
//
// The package is a pure function of its inputs: it prints nothing, reads no
// environment variables or files, and keeps no state between runs.
//
// Subpackage paritytest runs steps against the oracle's recorded states.
//
// Allowed imports from this module: graph, rules, rules/model, icons.
package enrich
