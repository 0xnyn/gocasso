---
title: "Annotations"
description: "A YAML file that adds what your code does not say: a title, labels, people, steps."
---

Use this when the diagram is missing people, outside services or the order in which things happen. An annotation file is YAML that adds to a diagram what the source does not say: a title, labels, people, connections, boxes and numbered steps. It can also leave things out. A `terravision.yml` or `gocasso.yml` beside your code is found by itself.

## The file

```yaml
format: 0.3
title: Web shop, production

add:                          # nodes that the code does not have
  tv_aws_users.customers: {}
connect:                      # arrows to draw
  tv_aws_users.customers:
    - aws_cloudfront_distribution.cdn: buys
remove:                       # nodes to leave out
  - aws_iam_role.*
update:                       # labels and attributes
  aws_s3_bucket.site:
    label: Pictures and pages
```

![Annotations](../../img/examples/06.png)

`--annotate` names another file, for title, labels and flows, and for Terraform also resources and arrows. It is joined with a `terravision.yml` or `gocasso.yml` of the source folder. Which files are read and how they are joined is in the [configuration file](../../reference/configuration.md); each section is in the [annotation file format](../../reference/annotation-format.md). To learn it step by step, take the tutorial [Annotate a diagram](../../tutorials/annotating-diagrams.md).

## Names

Use the names in the output of `gocasso graph`. For most resources that is the Terraform address, such as `aws_sqs_queue.orders`, with `module.<name>.` in front for one in a module.

- **A part is not a node of its own.** A listener is drawn as its load balancer, which is called after its kind, such as `aws_alb.main`. `gocasso explain aws_lb_listener.http` says so. The address in the code works too.
- **Copies**: `aws_subnet.app` means all copies, `aws_subnet.app~2` the second, in `update` and `flows`.
- **Types for what Terraform does not have** start with `tv_`: `tv_aws_users`, `tv_aws_internet`, `tv_azurerm_users`, `tv_gcp_users_icon` and [more](../../reference/graph-format.md#people-and-other-systems).

### Patterns

`*` stands for any text, also none. It is the only special sign.

| Pattern | Matches |
|---|---|
| `aws_iam_role.*` | All roles, in modules too |
| `*.logs` | Every node with the name `logs` |
| `aws_*_queue.*` | `aws_sqs_queue.orders` |
| `aws_sqs_queue.order` | Not `aws_sqs_queue.orders`: without `*` the whole name has to be right |

| Where | Patterns |
|---|---|
| Names in `remove`, keys in `update` | Yes |
| Keys in `connect` and `disconnect` | Yes, but a text on an arrow needs a key without `*` |
| Names in the lists of `connect` and `disconnect` | Yes: all nodes that match |
| `add`, `flows` | No |

`*` and `*.*` alone are refused with a warning, and so is a pattern in `remove` that matches every resource, such as `aws_*` on AWS. A pattern that matches nothing gives a warning too.

With `--compat terravision` only the text before the first `*` counts, so `*.logs` matches everything.

## Check a file

```sh
gocasso validate examples/06-annotations/flows.yml
```

[//]: # (output)

```text
OK: format, title, flows
```

This finds wrong sections and steps. For Terraform code, wrong names in `flows` are not reported when you draw. To find them, check against the graph:

```sh
infra=examples/06-annotations/infra
gocasso graph --source $infra --planfile $infra/plan.json --graphfile $infra/graph.dot \
  --outfile checked.tvg.json
gocasso validate examples/06-annotations/flows.yml --graph checked.tvg.json
```

[//]: # (output)

```text
...
OK: format, title, flows
```

With `--graph` the file is treated as one for a graph file, so `add`, `remove` and `disconnect` are errors there.

[Example 06](../../examples/06-annotations.md) has two files with nearly everything on this page, and what they draw.

## What can go wrong

- A name that is not in the graph gives a warning, or nothing for steps: check with `validate --graph`, as [above](#check-a-file).

## Next

- [Example 06](../../examples/06-annotations.md)
- [Annotation file format](../../reference/annotation-format.md)
- [Configuration file](../../reference/configuration.md)
- [AI suggestions](../../workflows/ai/suggestions.md)
