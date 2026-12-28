---
title: "How much to show"
description: "Show everything, or less: detail levels and large diagrams."
---

Use this when a diagram is too busy to read, or when you want the overview.

```sh
gocasso draw --source architecture.tvg.json --detail services
```

![A project with 97 resources, each service once](../../img/examples/15.png)

## The levels

| Level | Shows |
|---|---|
| `full` | Everything, if `--detail` is not given |
| `standard` | No networks and IAM detail, one node for the copies of a resource. `--simplified` is the same |
| `services` | From `standard`, one icon for each type of resource in each top-level container, with their number |

`standard` and `services` keep a connection through something left out only [where one thing works through the other](#links-through-what-is-left-out).

For `services`: a top-level container is one that is in no other. Containers in it are taken away; what they hold is directly in it. Resources in no container are one more group. A type with one resource keeps its node and label; several become one node, `Lambda ×3`. The count is that of `standard`: a resource with `count` is one. An arrow stays if there was one between any two members. Labels on arrows and flow steps are left out, as they are about single resources. Users, the internet and peerings stay as they are.

## Links through what is left out

In `standard`, and so in `services`, a link that ends at something left out goes on to what that leads to only if one thing works through the other:

| Left out | A link goes on | Example |
|---|---|---|
| Addresses, NAT gateways of Azure and Google Cloud, Cloud Routers, network interfaces, Lambda layers, parts of an AgentCore resource | Always | A NAT gateway, its Elastic IP, the internet gateway |
| Roles, instance profiles, IAM groups, managed identities, service accounts | Unless it comes from a policy | A job, its role, that role's policy, a queue |
| Policies and grants | Only from a role or another policy | Two buckets in one policy are not linked |
| Route tables, routes, associations, security groups and firewall rules, network ACLs, subnet groups, networks and all other boxes | Never | An S3 endpoint is entered in a route table; the NAT gateway in the same table is not its business |

An arrow from outside the cloud to an address goes to the resource that has the address: users to the load balancer, not to the internet. A box takes over what is in a box that is left out, but not what the resources in it point at.

### NAT gateways

One kind of link is not in the full view: compute (EC2, Fargate, ECS services, Lambda, EKS clusters) points at the NAT gateways that it uses, because the subnets and route tables that showed this are gone. If its network has no NAT gateway, it points at the internet gateway; that says only that both are in one network. If there is one, compute in a public subnet still points at the internet gateway (KW-215).

Which NAT gateways a resource uses follows from its subnet (KW-214): the association of the subnet, the route table, the `route` blocks and `aws_route` resources of that, and the NAT gateway they name. A subnet without an association has the main route table: that of an `aws_main_route_table_association`, else the `aws_default_route_table`, else one with only the routes that name the VPC. The ids in the plan are used where it has them, and the references in the code where they are only known after apply.

| The route table of the subnet | Links |
|---|---|
| Leads to NAT gateways | To those, and no others |
| Leads to an internet gateway and to no NAT gateway: a public subnet | To the internet gateway |
| Leads to neither | None |
| Leads to one of several, and which one is an open condition in the code | To each of these |
| Cannot be told | To all NAT gateways of the network, as with KW-09, so that nothing true is lost |

The last row applies to graph files, which have no routes; to plans without route tables; if an association, a route or its target is only known after apply and the code does not lead to a resource of the plan either; if several units of a [stack](../inputs/stacks.md) have route tables; and to a resource that is in a network but in none of its subnets. If one of several subnets of a resource is like that, all of the network's gateways count. An arrow to the internet gateway needs a route that certainly leads there, and says no more than that: a machine without a public address, or a Lambda function, cannot use it. A resource with another subnet that leads to a NAT gateway, or whose routes are not known, does not get one. `gocasso explain --simplified` names the subnet, the table and the route behind a link, or says that the routes are not known; asked for a link that a correction removed, it names the correction.

Azure and Google Cloud have no such links. Their NAT gateways are left out of these views, and the full view shows what the code says: the association leads from its own subnet to the NAT gateway in Azure, and a `google_compute_router_nat` is in the subnetwork that it names, or with its router.

## What can go wrong

- An arrow seems missing: check [links through what is left out](#links-through-what-is-left-out). `gocasso explain --simplified` names the route behind a link to a NAT gateway.
- For exploring a large diagram, the [interactive page](../output/html.md) has search and zoom.

## Next

- [Example 15](../../examples/15-large-diagrams.md), one project at three levels
- [Labels, titles and sizes](./labels.md)
- [Annotations](./annotations.md) to remove what does not matter
- [Layout engines](./layout.md)
