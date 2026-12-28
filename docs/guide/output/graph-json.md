---
title: "The graph as JSON"
description: "Write the architecture as data, edit it, and check it."
---

Use this to script against the architecture, or to keep the drawing apart from the code that it came from.

## graph

```sh
gocasso graph --source shop.tvg.json
gocasso graph --source tfdata.json --outfile shop
gocasso graph --source tfdata.json --show-services
```

The JSON goes to standard output and everything else to standard error, so it can be piped. With `--outfile shop` it goes to `shop.tvg.json`. You can edit such a file and draw it.

`--show-services` writes the sorted list of resource types instead.

The format is in the [graph file format](../../reference/graph-format.md). With plan files of [example 05](https://github.com/0xnyn/gocasso/tree/main/examples/05-plan-file-ci): [from Terraform to a graph file](../inputs/graph-file.md#from-terraform-to-a-graph-file-and-on).

## validate

```sh
gocasso validate shop.tvg.json
gocasso validate flows.yml
gocasso validate flows.yml --graph shop.tvg.json
```

It prints errors and warnings. With `--graph`, the names in the annotation file are checked against the graph.

## Same input, same file

With `SOURCE_DATE_EPOCH` set, two runs give the same bytes. A Terraform graph is sorted, so the order of your code does not matter. In a graph file the order of nodes is yours and does influence the layout. `--layout dot` depends on the Graphviz installed.

## What can go wrong

`validate` exits with 3 if there are errors or the file is not JSON or YAML, and with 1 if it cannot be read.

## Next

- [Annotations](../shape/annotations.md)
- [Use the graph in a pipeline](../../workflows/ci/index.md)
