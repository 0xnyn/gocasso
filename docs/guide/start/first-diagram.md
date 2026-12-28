---
title: "Your first diagram"
description: "From a few lines of JSON, then from your Terraform code."
---

Start here after [installing gocasso](./install.md). The first diagram needs nothing but the program; the later ones draw your own code.

## A diagram in 60 seconds

This needs nothing but gocasso: no Terraform, no cloud account, no network. Save this as `shop.tvg.json`:

```json
{
  "tv_aws_users.users": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_lambda_function.orders"],
  "aws_alb.web": ["aws_lambda_function.orders"],
  "aws_lambda_function.orders": ["aws_dynamodb_table.orders", "aws_sqs_queue.events"]
}
```

A VPC or subnet contains what it lists; anything else has an arrow to it. Then:

```sh
gocasso draw --source shop.tvg.json
```

The diagram is in `architecture.png`. Add `--show` to open it, or `--format svg,drawio` for other files.

## From Terraform code

With `terraform` or `tofu` installed, name the folder of a root module:

```sh
gocasso draw --source ./infra
```

This writes `architecture-aws.png`, or `-azure` or `-gcp`. gocasso runs `init` and `plan` in a private copy of the folder. It never applies anything and does not touch your state.

No cloud access? The code can be planned with placeholder credentials:

```sh
gocasso draw --source ./infra --mockcreds
```

## From an existing plan

Where a plan was made already, such as in a pipeline, gocasso only needs its files:

```sh
terraform plan -out=tfplan.bin
terraform show -json tfplan.bin > plan.json
terraform graph > graph.dot
gocasso draw --source . --planfile plan.json --graphfile graph.dot
```

## Next

- [Draw from a plan file](../inputs/plan-file.md)
- [The tutorial](../../tutorials/first-diagram.md) does the same step by step
- [Which input do I have?](../inputs/index.md)
- [How it works](./how-it-works.md)
