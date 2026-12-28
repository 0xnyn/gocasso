// Package typedrefs finds what each resource refers to, without the
// reference's detour over text: its steps 1 and 2 put values in place of
// variables with regular expressions, and step 5 searches the result for names
// (KW-156 to KW-174).
//
// [Collect] runs before step 1, on the state as it was read. It takes the
// references that Terraform itself lists in the plan's configuration, and from
// the source what the plan leaves out: the definitions of locals, dynamic blocks,
// lifecycle and connection blocks, and which index a reference has. It follows
// variables to the arguments of the module call, locals to their definition and
// module.x.y to the output, and leaves the result in [enrich.State.References],
// where step 5 finds it.
//
// It does nothing unless the correction of KW-197 is on.
//
// [Routes] runs after it. It finds out which NAT gateways the route table of each
// subnet leads to, by the ids in the plan and by these references, for the
// simplified view (KW-214), and which internet gateways (KW-215).
//
// Allowed imports from this module: enrich, graph.
package typedrefs
