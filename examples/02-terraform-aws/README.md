# A web shop on AWS, from Terraform

A project of the usual size: a VPC over three zones with public and private subnets, a load balancer, a service on ECS Fargate, PostgreSQL, two buckets, CloudFront and an IAM role. It plans **without an AWS account**.

![The shop: CloudFront, a load balancer, Fargate tasks and PostgreSQL in three zones](output/shop.png)

## Run it

You need Terraform 1.4 or later, or OpenTofu, and a network for the AWS provider, which `init` downloads (almost 700 MB on disk).

<!-- needs: terraform -->
```sh
gocasso draw --source examples/02-terraform-aws --mockcreds \
  --format png,svg --scale 1 --outfile examples/02-terraform-aws/output/shop.png
```

`--mockcreds` plans with placeholder credentials. gocasso also tries them by itself when it finds no others. It plans in a private copy, so this folder gets no `.terraform`, and nothing is ever applied.

The same as data, and as a page to click through:

<!-- needs: terraform -->
```sh
gocasso graph --source examples/02-terraform-aws --mockcreds \
  --outfile examples/02-terraform-aws/output/shop.tvg.json
gocasso html --source examples/02-terraform-aws --mockcreds \
  --outfile examples/02-terraform-aws/output/shop.html
```

[shop.tvg.json](output/shop.tvg.json) is a [graph file](../01-quickstart-graph-file): you can edit it and draw that. [shop.html](output/shop.html) is one file with search, zoom and the attributes of each resource. The database password is not in it; see [example 08](../08-interactive-html-overlays).

## What to look at

| In the diagram | In the code |
|---|---|
| Three zones, each with a public and a private subnet and their address ranges | `count = length(var.zones)` in [network.tf](network.tf) |
| **One load balancer drawn three times**, a copy in each zone | `aws_lb.api`, which is in all public subnets |
| One "Fargate API" in each zone | `aws_ecs_service.api`; its task definition is part of it |
| Three PostgreSQL icons, one for each subnet of the subnet group | `aws_db_instance.orders`. With `multi_az` AWS runs two, not three: the diagram shows where it can be |
| Users, the Internet, a log group and an ECR repository | Users and the Internet are not in the code. The log group is, the repository is not: gocasso, like TerraVision, assumes that a container service has one. Such guesses have a dashed frame in the picture, and are not in the graph file |
| No listener, target group or subnet group | They are parts of what they belong to |

Ask about anything that surprises you:

<!-- needs: terraform -->
```sh
gocasso explain aws_db_instance.orders --source examples/02-terraform-aws --mockcreds
```

## Made to be planned offline

- **No data sources that ask AWS.** `data "aws_availability_zones"` needs an account, so the zones are written out in [variables.tf](variables.tf).
- [terravision.yml](terravision.yml) sets the title and leaves out one resource that is only a setting of CloudFront. gocasso finds a file of that name by itself. [Example 06](../06-annotations) shows what else it can do.

The same folder is drawn with OpenTofu in [example 14](../14-opentofu).
