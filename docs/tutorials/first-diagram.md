---
title: "Your first diagram"
description: "Draw a picture from a few lines of JSON, then from Terraform code."
---

[//]: # (folder: empty)

**Time:** ten minutes. In ten minutes you have a picture of a small architecture, first from a file that you write, then from Terraform code. Do either half, or both.

**You need** `gocasso` on your PATH. There is no release yet: [build it](../guide/start/install.md), which takes a few minutes the first time. Then make an empty folder and go there. Check that it works:

```sh
gocasso version
```

## From a graph file

This half needs no Terraform and no cloud account.

**1. Write down what there is.** Save this as `shop.tvg.json`:

[//]: # (file: shop.tvg.json)

```json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_alb.web": ["aws_ecs_fargate.shop"],
  "aws_ecs_fargate.shop": ["tv_aws_rds_postgres.orders", "aws_s3_bucket.pictures"]
}
```

Each line is a thing and what it has an arrow to. A name has two parts: the type picks the icon, and the rest becomes the label.

**2. Draw it.**

```sh
gocasso draw --source shop.tvg.json
```

[//]: # (output)

```text
Wrote architecture.png
```

Open `architecture.png`, or add `--show` to the command to have it opened.

**3. Put it in a network.** A VPC and a subnet are containers: what they list is drawn in them. Replace the file by this:

[//]: # (file: shop.tvg.json)

```json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_ecs_fargate.shop", "tv_aws_rds_postgres.orders"],
  "aws_alb.web": ["aws_ecs_fargate.shop"],
  "aws_ecs_fargate.shop": ["tv_aws_rds_postgres.orders", "aws_s3_bucket.pictures"]
}
```

**4. Check it and draw it again**, with a title, and as SVG for the web too:

```sh
gocasso validate shop.tvg.json
gocasso draw --source shop.tvg.json --title "The shop" --format png,svg --outfile shop
```

[//]: # (output)

```text
OK: 8 nodes, 9 edges
Wrote shop.png
Wrote shop.svg
```

You have made `shop.png` and `shop.svg`. Keep `shop.tvg.json`: it is the source of the picture.

## From Terraform code

This half needs Terraform 1.4 or later, or OpenTofu, and a network for the AWS provider. It needs no AWS account.

**1. Write some code**, or go to a project of yours and skip this step. Save this as `infra/main.tf`:

[//]: # (file: infra/main.tf)

```terraform
terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.100"
    }
  }
}

provider "aws" {
  region = "eu-west-1"
}

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
}

resource "aws_subnet" "app" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.0.1.0/24"
  availability_zone = "eu-west-1a"
}

resource "aws_instance" "shop" {
  ami           = "ami-0123456789abcdef0"
  instance_type = "t3.micro"
  subnet_id     = aws_subnet.app.id

  tags = {
    Pictures = aws_s3_bucket.pictures.bucket
  }
}

resource "aws_s3_bucket" "pictures" {
  bucket = "example-shop-pictures"
}
```

**2. Draw the folder.**

[//]: # (needs: terraform)

```sh
gocasso draw --source infra --mockcreds
```

[//]: # (output)

```text
...
Wrote architecture-aws.png
```

gocasso has run `terraform init` and `terraform plan` in a private copy, with placeholder credentials. Nothing was applied, and nothing in `infra` has changed. The first run downloads the provider, which can take minutes.

The name ends in the provider, because a project can have more than one. Give `--outfile shop.png` to choose the whole name.

**3. Ask about it.** You never wrote an arrow. Where is this one from?

[//]: # (needs: terraform)

```sh
gocasso explain aws_s3_bucket.pictures --source infra --mockcreds
```

[//]: # (output)

```text
...
aws_s3_bucket.pictures
  Status: in the graph
...
```

The answer names the attribute that refers to the bucket.

## If it does not work

- `There is nothing to draw`, or few resources: a reusable module creates little by itself. Name a folder that uses it.
- The plan fails because of a data source: it looks up something that exists, for which AWS wants real credentials. Leave out `--mockcreds` and use yours, or draw from [plan files](./from-terraform-to-pr-comment.md).
- Code that uses the providers `azuread` or `azapi` needs `az login`, or plan files.

[Troubleshooting](../guide/help/troubleshooting.md) has more.

## Next

- [Annotate the diagram](./annotating-diagrams.md): title, labels, numbered steps
- [Edit it in draw.io](./editing-in-drawio.md)
- [All about graph files](../guide/inputs/graph-file.md)
