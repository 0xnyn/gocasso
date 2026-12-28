---
title: "Why is this in my diagram?"
sidebarTitle: "Why is this here?"
description: "Ask gocasso where a node or arrow comes from, and what became of one that is missing."
---

Use this when a diagram shows something you did not write, or hides something you did.

```sh
gocasso explain aws_lambda_function.orders --source shop.tvg.json
gocasso explain 'aws_alb.web -> aws_lambda_function.orders' --source shop.tvg.json
```

Name several at once to get an answer for each. If one is unknown, similar names are listed on standard error, the others are answered all the same, and the exit code is 1.

A diagram has nodes that are in no plan, one node for several resources, copies of others, and arrows that nobody wrote. `gocasso explain` says which step added, merged, copied or removed something, and why, and what became of a resource that is not there. That is of most use with Terraform code or a `tfdata.json`; in a graph file, everything is there because it was written there. If the answer depends on a [correction](./corrections.md), it says which, and what would be there without it.

For example:

```
aws_wafv2_web_acl.alb -> aws_alb.main~1
  Status: in the graph: an arrow
  History:
    05 add_relations
       aws_wafv2_web_acl_association.alb -> aws_lb.main is added: the attribute resource_arn of aws_wafv2_web_acl_association.alb refers to aws_lb.main
    07 consolidate_nodes
       aws_wafv2_web_acl.alb -> aws_lb.main continues aws_wafv2_web_acl_association.alb -> aws_lb.main
    10 handle_special_resources (handler aws_lb, function aws_handle_lb)
       aws_wafv2_web_acl.alb -> aws_alb.main continues aws_wafv2_web_acl.alb -> aws_lb.main
    12 create_multiple_resources
       aws_wafv2_web_acl.alb -> aws_alb.main~1 continues aws_wafv2_web_acl.alb -> aws_alb.main
```

```sh
gocasso explain 'aws_wafv2_web_acl.alb -> aws_alb.main~1' --source ./infra
```

## What you can ask for

| Query | Finds |
|---|---|
| `aws_alb.main~1` | That node |
| `aws_subnet.p[0]` | The node or nodes of this resource, whatever their number |
| `aws_subnet.p` | All instances, each on its own, after a line with their number |
| `module.m.aws_subnet.p`, if the module or the subnet has a `count` or `for_each` | All instances in all instances of the module. `module.m["a"].aws_subnet.p` means those of one |
| `module.m` | A list of the planned resources in the module and the modules in it, each with the nodes that show it. In a link, all of them |
| `aws_lb.this`, if it is only in modules | It, in any module |
| `aws_lb_listener.http`, which was merged into another node | Its story up to now, and all nodes that stand for it in the end |
| `tv_aws_fargate.ecs~1` | The same node as `aws_fargate.ecs~1`. The rules use the second name; graph files, and the answers, have the first, with the other in parentheses |
| `aws_vpc.main -> aws_subnet.a` | The link |

For any other name up to five similar names are listed.

"In the graph" is what `explain` knows. Drawing leaves out hidden types. If anything else is not in the picture, such as a peering whose networks cannot be told, `draw` and `validate` print a warning.

## How sure it is

gocasso compares the graph before and after each step and finds out which names and links replace which.

## What can go wrong

- Some reasons are general, those of the steps that do one thing for each provider.
- A reason names an attribute, never its value, which may be a secret.
- Labels, attributes and order are not traced, only nodes and links. A link that is listed twice counts once.
- What drawing leaves out is not known here, except for hidden types.

## Next

- [Corrections](./corrections.md)
- [Troubleshooting](../help/troubleshooting.md#something-is-missing-or-should-not-be-there)
