# Modules, count and for_each

A plan has every instance, and so has the diagram: what a `count` or a `for_each` makes is drawn as often as it will exist. This example has one module called once, one called for each of two services, a `count` in both, and a `for_each` over names.

![Two services with one and two servers, in two zones](output/services.png)

## Run it

The plan files are in [infra](infra), so no Terraform is needed:

```sh
gocasso draw --source examples/07-modules-count-foreach/infra \
  --planfile examples/07-modules-count-foreach/infra/plan.json \
  --graphfile examples/07-modules-count-foreach/infra/graph.dot \
  --title "Two services from one module" --format png,svg --scale 1 \
  --outfile examples/07-modules-count-foreach/output/services.png
```

With Terraform, `gocasso draw --source examples/07-modules-count-foreach/infra --mockcreds` does the same.

## How the names are made

| Code | Node in the graph | Label |
|---|---|---|
| `aws_vpc.this` in `module "network"` | `module.network.aws_vpc.this` | Network |
| `aws_subnet.private[1]` there | `module.network.aws_subnet.private[1]~2` | Subnet Private |
| `aws_instance.app[1]` in `module "service"`, for `orders` | `module.service["orders"].aws_instance.app[1]~2` | EC2 Orders |
| `aws_s3_bucket.store["exports"]` | `aws_s3_bucket.store["exports"]` | S3 Bucket Exports |

- **`~2` is a copy number.** It counts from 1 where Terraform's index counts from 0.
- **A resource in several subnets** is one in the code and has a numbered copy in each subnet, such as the load balancer of [example 02](../02-terraform-aws).
- **A module is no box.** Its resources are drawn where they are in the network. A name such as `this` says little, so the label uses that of the module.

`--use-tf-names` shows the addresses in the picture:

```sh
gocasso draw --source examples/07-modules-count-foreach/infra \
  --planfile examples/07-modules-count-foreach/infra/plan.json \
  --graphfile examples/07-modules-count-foreach/infra/graph.dot \
  --use-tf-names --format svg \
  --outfile examples/07-modules-count-foreach/output/addresses.svg
```

## Ask where a node comes from

`explain` takes the address as Terraform writes it. Quote it, because of the brackets:

```sh
gocasso explain 'module.service["orders"].aws_instance.app[1]' 'aws_s3_bucket.store' \
  --source examples/07-modules-count-foreach/infra \
  --planfile examples/07-modules-count-foreach/infra/plan.json \
  --graphfile examples/07-modules-count-foreach/infra/graph.dot
```

<!-- output -->
```text
...
module.service["orders"].aws_instance.app[1]~2
  Status: in the graph
  Stands for: module.service["orders"].aws_instance.app[1]
...
  Inside:
    module.network.aws_subnet.private[1]~2
       since 05 add_relations: the attribute subnet_id of module.service["orders"].aws_instance.app[1]~2 refers to module.network.aws_subnet.private[1]~2
  Arrows:
    module.service["orders"].aws_instance.app[1]~2 -> module.service["orders"].aws_sqs_queue.jobs
...
aws_s3_bucket.store["documents"]
  Status: in the graph
...
aws_s3_bucket.store["exports"]
  Status: in the graph
...
```

The subnet was found although the module only gets `var.subnet_ids`: gocasso follows the variable to the output of the other module. A name without an index, such as `aws_s3_bucket.store`, means all instances, and the path of a module lists what is in it:

```sh
gocasso explain module.network.aws_subnet.private module.network \
  --source examples/07-modules-count-foreach/infra \
  --planfile examples/07-modules-count-foreach/infra/plan.json \
  --graphfile examples/07-modules-count-foreach/infra/graph.dot
```

<!-- output -->
```text
...
module.network.aws_subnet.private: 2 instances in the plan

module.network.aws_subnet.private[0]~1
...
module.network.aws_subnet.private[1]~2
...
module.network: 3 resources in the plan
  module.network.aws_subnet.private[0]: in the graph as module.network.aws_subnet.private[0]~1
  module.network.aws_subnet.private[1]: in the graph as module.network.aws_subnet.private[1]~2
  module.network.aws_vpc.this: in the graph
```
