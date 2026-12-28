// Package shaping ports the enrichment steps that decide what is one node and
// what is in which box, whatever the resource types:
//
//   - step 7, [ConsolidateNodes]: families of resources become one node;
//   - step 11, [HandleVariants]: a resource gets the type of its variant;
//   - step 17, [GroupRepeatedTypes]: many icons of one type get a box;
//   - step 18, [PlaceAnnotationGroups]: the user's own groups;
//
// and [Simplify], the transformation behind --simplified, which runs after all
// steps. Its counterpart for exported graphs, innermost_listings, is
// graph.Export.
//
// # Links through what the simplified view removes
//
// The reference joins every link that ends at a removed node with every link
// that starts there. With the correction KW-213, a link goes on only if the
// node at its end is one that its user works through:
//
//   - carriers, always: addresses, NAT gateways, routers, network interfaces, and
//     the parts of an AgentCore resource;
//   - identities, such as a role: who has one may do what it is granted;
//   - grants, such as a policy, only from an identity. What a policy names has
//     nothing to do with the rest that it names;
//   - helpers, never: route tables, routes, associations, security groups and
//     their rules, subnet groups, and all boxes. Being in the same table is no
//     connection.
//
// A type that is in no list is a helper. Two more rules: an arrow from outside the
// cloud to an address goes to the resource that has the address, not to
// something else outside; and a box takes over what is in a removed box, but not
// what the removed resources in it point at.
//
// Compute also gets links to NAT gateways, which are no joined links: to those
// that the routes of its subnet lead to (KW-214), or if these are not known, to
// those of its own network (KW-09). Compute in a public subnet gets one to the
// internet gateway (KW-215).
//
// The steps are faithful to the reference (project/planning/13, ID-1). Behaviour that
// looks wrong but is the reference's is marked "Upstream quirk:".
//
// Python raises an AttributeError on an empty node name in a list of links.
// Here such a name has no type and matches nothing.
package shaping
