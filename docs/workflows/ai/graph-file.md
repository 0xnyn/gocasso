---
title: "Let an assistant write a graph file"
sidebarTitle: "Write a graph file"
description: "Describe a system, let any assistant write the file, then check and draw it."
---

Use this when your assistant has no MCP and cannot run commands, for example a chat in a web browser. It writes text; you run gocasso. No Terraform and no cloud account are involved.

[//]: # (folder: empty)

## 1. Describe the system

Give the assistant the [rules of the graph format](../../reference/graph-format.md) and what you want:

> Write a gocasso graph file, JSON, for this: users reach a shop through CloudFront, which serves files from S3 and sends API calls to a load balancer. A Lambda function in a private subnet handles orders, stores them in DynamoDB and puts events on an SQS queue. Each key is `<terraform_type>.<name>`, each value the list of what it connects to or contains.

## 2. Save the answer

Save the reply as `shop.tvg.json`. A correct one looks like this:

[//]: # (file: shop.tvg.json)

```json
{
  "tv_aws_users.users": ["aws_cloudfront_distribution.cdn"],
  "aws_cloudfront_distribution.cdn": ["aws_s3_bucket.website", "aws_alb.api"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.api"],
  "aws_subnet.private": ["aws_lambda_function.orders"],
  "aws_alb.api": ["aws_lambda_function.orders"],
  "aws_lambda_function.orders": ["aws_dynamodb_table.orders", "aws_sqs_queue.events"],
  "aws_group.shared_services": ["aws_cloudwatch_log_group.orders"]
}
```

## 3. Check it

```sh
gocasso validate shop.tvg.json
```

[//]: # (output)

```text
OK: 12 nodes, 11 edges
```

## 4. Draw it

```sh
gocasso draw --source shop.tvg.json --format png,drawio --outfile shop
```

[//]: # (output)

```text
Wrote shop.png
Wrote shop.drawio
```

Change the picture by changing the file, or ask the assistant to, and draw again. Commit the `.tvg.json`: it is the source of the diagram.

## Labels and numbered steps

Ask for an annotation file as well. It names nodes of the graph and can label arrows, set address ranges and add numbered steps, but not add or remove anything:

[//]: # (file: flows.yml)

```yaml
format: "0.2"
title: "Shop"
connect:
  aws_lambda_function.orders:
    - aws_dynamodb_table.orders: "Stores orders"
flows:
  order:
    description: "A customer places an order"
    steps:
      - resource: tv_aws_users.users
        detail: "Opens the shop"
      - resource: aws_alb.api -> aws_lambda_function.orders
        detail: "Sends the order"
```

```sh
gocasso validate flows.yml --graph shop.tvg.json
gocasso draw --source shop.tvg.json --annotate flows.yml --outfile shop-flows
```

[//]: # (output)

```text
OK: format, title, connect, flows
Wrote shop-flows.png
```

![The shop with its title, a label and two numbered steps: users, CloudFront and S3, a load balancer and a function in two subnets of a VPC, a table, a queue and a log group](../../img/ai/graph-file-shop.png)

## Common mistakes

`validate` finds what a model gets wrong most often. This reply has a misspelt type and an arrow to a subnet:

[//]: # (file: draft.tvg.json)

```json
{
  "aws_vpc.main": ["aws_subnet.app"],
  "aws_subnet.app": ["aws_lamda_function.api"],
  "aws_alb.web": ["aws_subnet.app", "aws_cloudwatch_log_group.api"],
  "aws_lamda_function.api": ["aws_dynamodb_table.orders"]
}
```

```sh
gocasso validate draft.tvg.json
```

[//]: # (output)

```text
WARNING: Unknown type 'aws_lamda_function' draws a blank icon. Did you mean aws_lambda_function or aws_lambda_function_url or aws_appsync_function? Use a type from the supported node types list.
WARNING: Arrow aws_alb.web -> aws_subnet.app is not drawn: aws_subnet is a container. Point at a node inside it.
OK: 6 nodes, 5 edges
```

Warnings do not stop a drawing and the exit code is 0. Paste them back to the assistant. Errors, such as two clouds in one file, exit with 3:

[//]: # (file: mixed.tvg.json)

```json
{"aws_lambda_function.a": ["azurerm_storage_account.b"]}
```

[//]: # (exit: 3)

```sh
gocasso validate mixed.tvg.json
```

[//]: # (output)

```text
Graph mixes aws_* and azurerm_* resources; use one cloud provider per graph.
Error: mixed.tvg.json is not a valid graph: 1 error
```

| The model did | What you see | Fix |
|---|---|---|
| Used a type that does not exist | A warning with similar names, and a blank icon | Use a type from the [list](https://github.com/0xnyn/gocasso/blob/main/assets/skill/gocasso-cloud-diagrams/references/node-types.md) |
| Pointed an arrow at a network or subnet | A warning; the arrow is not drawn | Point at a node inside it |
| Put two clouds in one file | An error, exit 3 | One file for each cloud |
| Wrote a text where a list belongs, or a trailing comma | An error, exit 3 | Valid JSON, and every value a list |
| Chose `aws_lb` or `aws_db_instance` | No warning; a generic icon | Ask for [the specific type](../../reference/graph-format.md#the-right-type) |

## Next

- [Write a graph by hand](../../guide/inputs/graph-file.md)
- [Graph file format](../../reference/graph-format.md)
- [The skill](./skill.md), if the assistant can run these commands itself
