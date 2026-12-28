---
title: "Marks and the legend"
description: "The marks on a picture, where they are, and which resource gets them."
---

Use this when you want to read the marks on a diagram, or choose which of them it shows.

```sh
example=examples/08-interactive-html-overlays
gocasso draw --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --changes --marks changes --outfile changes.png
```

![Planned changes as marks](../../img/marks-changes.png)

## What can be shown

| Flag | Meaning |
|---|---|
| `--marks` | What formats other than `html` show as signs on the resources: `changes`, `drift`, `cost` or `none`. The first of these that you asked for, if not given |

`draw` takes `--state`, `--drift`, `--changes` and `--cost` too. It prints a summary, and shows one of changes, drift and costs as signs on the resources (`--marks`): `+` created, `~` updated, `-` deleted, `±` replaced, `≠` drifted, or an amount. A legend below the diagram explains the signs that are in it. Only the `html` format has the details and the deployed values.

The facts that you can add, each about Terraform addresses, are deployed values, security findings, planned changes, drift and costs. The HTML page shows all of them; the other formats show changes, drift or costs as marks.

## Where the marks are

| Sign | Place |
|---|---|
| Flow steps | Top left of a node |
| Security group badge | Above a node, at the right; in a container, top right |
| Mark of a node or peering | Bottom right of the icon, over the picture and never over the label |
| Mark of a container | In its margin: bottom right, or top left where the caption is at the bottom (Azure) |
| Number of findings (HTML only) | On the top right corner of the element |

A mark that is too long for its icon gets smaller. Container marks are small, because margins are.

| Tone | Colour | | Tone | Colour |
|---|---|---|---|---|
| `create` | `#1A7F37` | | `drift` | `#BC4C00` |
| `update` | `#F2B705`, dark text | | `cost` | `#0B5CAD` |
| `replace` | `#8250DF` | | `quiet`, others | `#57606A` |
| `delete` | `#CF222E` | | | |

| Format | How |
|---|---|
| SVG, pixels, PDF | Drawn on the picture; in SVG the title is a tooltip |
| draw.io | A cell `<id>/mark` in the cell of its node, with a tooltip. It moves with the node, and `--update` renews it |
| HTML | The page shows those of one at a time, with a legend; the overlay's button changes to it. What no node shows is listed in the tab |

## The legend

Below the diagram is a legend of the marks that are in it, with a heading for the overlay: "Planned changes", "Compared with the state" or "Costs". The HTML page has a legend of its own that changes with the overlay.

## Inferred resources

With the correction KW-07, what gocasso made up, such as the log group of a function, has a dashed grey frame, and the legend explains it. SVG adds "(inferred)" to the description, draw.io a tooltip, HTML a sentence in the details. The label stays as it is. A graph file has no attributes, so nothing in it is marked.

## Which node shows a resource

Nodes and resources have different names. gocasso tries these in turn; the first that finds a node wins.

| Rule | Resource | Node |
|---|---|---|
| Same address, without the copy number and a repeated key; and copies of a security group | `aws_subnet.p[0]`, `aws_subnet.p["a"]`, `aws_security_group.alb` | `aws_subnet.p[0]~1`, `aws_subnet.p["a"][a]`, `aws_security_group.alb_elb~1` |
| Lost its index | `aws_instance.w[1]` | `aws_instance.w~2`, or `aws_instance.w` for all |
| Merged (`consolidated_into`), then perhaps redrawn | `module.alb.aws_lb.this[0]` | `aws_lb.elb` and `aws_alb.elb~1` |
| Redrawn as a variant, with or without its module, key and number | `aws_rds_cluster.this`, `module.m.aws_db_instance.pg` | `aws_rds_aurora_mysql.this~1`, `module.m.aws_rds_postgres.pg~1` |
| Shown as a badge | a network security group | the subnet it is on |
| Neither has a partner, and both are the only ones of their type | | |

## What can go wrong

- A resource that no node shows has no mark. The HTML page lists it in the tab of its facts.

## Next

- [Plan changes](./plan-changes.md), [drift](./drift.md), [costs](./costs.md), [findings](./security.md)
