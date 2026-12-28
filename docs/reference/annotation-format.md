---
title: "Annotation file format"
description: "Every section of an annotation file."
---

To learn it step by step, take the tutorial [Annotate a diagram](../tutorials/annotating-diagrams.md). This page is for looking things up.

The sections of a `terravision.yml`, `gocasso.yml` or `--annotate` file. Which files are read is in the [configuration file](./configuration.md); how to use them is in [annotations](../guide/shape/annotations.md).

## add

```yaml
add:
  tv_aws_users.customers: {}
  external_api.stripe: {}
  aws_group.payments: {}
```

A new node is only of use with a `connect`. A type that gocasso does not know, such as `external_api`, is drawn without an icon, with a warning.

`aws_group`, `azurerm_group` and `tv_gcp_logical_group` are boxes: see [Boxes](#boxes-of-your-own). `add` is a mapping, not a list: do not forget the `{}`.

## connect

```yaml
connect:
  aws_lambda_function.worker:
    - external_api.stripe: charges the card
    - aws_s3_bucket.invoices
```

This draws arrows from the key to each name in the list. The key has to be in the graph or under `add`, or there is a warning and no arrow. A name in the list that does not exist is drawn as a new node, and a warning names the one that you may have meant.

A text for an arrow that **is there already** is written on it, whichever way it points, and no second arrow is drawn. A name without a text always draws an arrow in the direction given.

### Boxes of your own

If the key is a box, the list is what is in it:

```yaml
add:
  aws_group.payments: {}
connect:
  aws_group.payments:
    - aws_lambda_function.worker
    - aws_dynamodb_table.orders
```

The box is dashed and named after its name, here "Payments Group". A resource is drawn in one box only, so group what is at the same level, not a machine in a subnet with a bucket outside.

## disconnect

```yaml
disconnect:
  aws_iam_role.lambda:
    - aws_lambda_function.worker
```

This takes out the arrows between the key and each name in the list, whichever way they point, and between all their copies.

With `--compat terravision` only the link from the key to the name goes, at an early step, so that the arrow can turn round or come back.

## remove

```yaml
remove:
  - aws_cloudwatch_log_group.*
  - aws_iam_role.lambda
```

The nodes go, and the links to them. What was connected only through a removed node has no arrow afterwards; draw one with `connect`. `remove` wins over `add`.

## update

```yaml
update:
  aws_sqs_queue.failed:
    label: Orders that failed five times
  aws_sqs_queue.orders:
    edge_labels:
      - aws_lambda_function.worker: up to 10 at a time
  aws_vpc.main:
    cidr_block: 10.0.0.0/16
```

| Attribute | Does |
|---|---|
| `label` | Replaces the text below an icon or the name of a box |
| `edge_labels` | Texts on arrows that are there, from this node. The direction has to be that of the picture |
| `cidr_block` (AWS), `address_space` and `address_prefixes` (Azure), `ip_cidr_range` (Google Cloud) | The address range in the name of a network or subnet |

A name that is not in the graph gives a warning, with a similar one if there is any.

## flows

```yaml
flows:
  order:
    description: A customer places an order
    color: "#1F6FB2"
    steps:
      - resource: tv_aws_users.customers -> aws_apigatewayv2_api.orders
        xlabel: Order
        detail: The page sends the order to the API
      - resource: aws_lambda_function.intake
        xlabel: Check
        detail: The function checks it
```

| Field | |
|---|---|
| `description` | Of the flow |
| `color` | Of the numbers, optional |
| `resource` | A node, or an arrow as `a -> b`, with spaces, in either direction. It is the only one that a step must have |
| `xlabel` | A word or two, for the legend |
| `detail` | A sentence, for the legend |

Steps are numbered through all flows, in the order of the file. A step on a box, or on what is not in the graph, gets no number in the picture but stays in the legend.

## The YAML

Annotation files are YAML 1.1, read as PyYAML does it, whether they come from `--annotate`, your source folder, an AI reply or the MCP server. Anchors, aliases and merge keys work. Aliases may stand for at most 50,000 values more than are written, and nothing may be nested deeper than 200 levels, aliases included: a text of 324 bytes could otherwise use up all memory.
