# Quick start: a diagram from a graph file

A photo-sharing service, drawn from 21 lines of JSON. It needs gocasso and nothing else: no Terraform, no cloud account, no network.

![Users reach a load balancer in two zones through CloudFront](output/photos.png)

## Run it

From the top folder of the repository, with `gocasso` on your PATH ([how to build it](../README.md#before-you-start)):

```sh
gocasso validate examples/01-quickstart-graph-file/photos.tvg.json
```

<!-- output -->
```text
OK: 18 nodes, 24 edges
```

```sh
gocasso draw --source examples/01-quickstart-graph-file/photos.tvg.json \
  --title "Photo sharing" --format png,svg,pdf --scale 1 \
  --outfile examples/01-quickstart-graph-file/output/photos
```

This writes `photos.png`, `photos.svg` and `photos.pdf` to [output](output). `--scale 1` keeps the PNG small for this repository; leave it out for a sharper one.

## The format in five lines

1. The file is one JSON object. Each key is a node, `<type>.<name>`, and its value lists other nodes.
2. The type is that of the Terraform resource, such as `aws_sqs_queue`, and picks the icon. The name becomes the label.
3. If a node is a **container**, such as a VPC, a zone or a subnet, the nodes that it lists are drawn **in** it.
4. If it is anything else, there is an **arrow** to each of them.
5. `~1` and `~2` tell copies of one thing apart, such as a load balancer that is in two subnets.

[photos.tvg.json](photos.tvg.json) has all five. [The graph file format](../../docs/reference/graph-format.md) has the rest.

## What to look at

- `aws_alb.web~1` is listed twice: in its subnet, which holds it, and by CloudFront, which points at it.
- `tv_aws_users.visitors` is outside the AWS frame. Types that start with `tv_` are for what Terraform has no resource for.
- The database is `tv_aws_rds_postgres`, not `aws_db_instance`. A graph file has no attributes, so the type has to say which engine it is.

## When something is wrong

[broken.tvg.json](broken.tvg.json) has two mistakes that `validate` finds:

<!-- exit: 3 -->
```sh
gocasso validate examples/01-quickstart-graph-file/broken.tvg.json
```

<!-- output -->
```text
'aws_subnet.data': value must be a list of node addresses
Graph mixes aws_* and azurerm_* resources; use one cloud provider per graph.
...
```

The exit code is 3, so a script can tell. After these are mended it also warns about the type `aws_lamda_function`, which has no icon because it is misspelt.
