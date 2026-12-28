---
title: "A graph file you write by hand"
sidebarTitle: "A graph file"
description: "Describe an architecture as JSON, without Terraform and without a cloud account."
---

Use this to sketch a design that does not exist yet, or to edit what gocasso wrote. gocasso draws the file as written.

[//]: # (file: shop.tvg.json)

```json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_lambda_function.orders"],
  "aws_alb.web": ["aws_lambda_function.orders"],
  "aws_lambda_function.orders": ["aws_dynamodb_table.orders"]
}
```

```sh
gocasso validate shop.tvg.json
gocasso draw --source shop.tvg.json --title "Shop"
```

[//]: # (output)

```text
OK: 7 nodes, 7 edges
Wrote architecture.png
```

Save the file with the ending `.tvg.json`. Other names that end in `.json` work too.

A VPC or subnet contains what it lists; anything else has an arrow to it. The rules, the containers and the types are in the [graph file format](../../reference/graph-format.md).

![The photo service of example 01, drawn from a graph file](../../img/examples/01.png)

## From Terraform to a graph file, and on

`gocasso graph` writes the graph of Terraform code as such a file, which you can edit and draw:

```sh
infra=examples/05-plan-file-ci/infra
gocasso graph --source $infra --planfile $infra/plan.json --graphfile $infra/graph.dot \
  --outfile orders.tvg.json
gocasso draw --source orders.tvg.json --outfile orders.svg
```

The file has names and links only. Address ranges and other attributes are left behind, so the picture has a little less than one drawn from the code.

## Check files by schema

There is a [JSON Schema](https://github.com/0xnyn/gocasso/blob/main/assets/skill/gocasso-cloud-diagrams/references/graph.schema.json) for editors. In VS Code, with a copy of it in your project:

```json
{
  "json.schemas": [{ "fileMatch": ["*.tvg.json"], "url": "./graph.schema.json" }]
}
```

The schema knows the form. `gocasso validate` also knows types, containers and clouds, so use that in scripts: it exits with 3 if there are errors.

## Start from an example

There are [59 designs](https://github.com/0xnyn/gocasso/tree/main/testdata/graphs/gallery) for the three clouds. [Example 01](../../examples/01-quickstart-graph-file.md) is a small one with an explanation.

## What can go wrong

- `gocasso validate` finds what a file may not have, and exits with 3.
- Some types are not drawn as you may expect: [what is not drawn as you may expect](../../reference/graph-format.md#what-is-not-drawn-as-you-may-expect).

## Next

- [Let an assistant write it](../../workflows/ai/graph-file.md)
- [Annotate it](../shape/annotations.md)
- [Edit it in draw.io](../../workflows/drawio/editing.md)
