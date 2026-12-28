// Package overlay puts facts about resources on a diagram: deployed values,
// security findings, planned changes, drift and costs. An [Overlay] says what
// is known about Terraform addresses; an [Index] says which nodes of a diagram
// show a resource; [Index.Place] joins the two. Nothing here depends on an
// output format. See project/internals/overlays.md.
//
// Adapters read a source into an Overlay: [ReadState] a Terraform state,
// [ReadFindings] the results of a security scanner, which [Scan] can run.
// [ReadPlan], [ReadDrift] and [ReadCosts] return a report besides the Overlay,
// and a [Mark] for each node.
// Subpackage redact hides secrets. [Strict] makes a state and a debug dump that have
// only what strict mode allows.
//
// Allowed imports from this module: enrich, graph, rules,
// rules/model, overlay/redact.
package overlay
