---
title: "Edit a diagram in draw.io"
description: "Arrange by hand, change the architecture, and keep your arrangement."
---

An automatic arrangement is rarely the one that you would have made. In this tutorial you arrange a diagram by hand, then the architecture changes, and your arrangement stays.

**You need** gocasso, and [draw.io](https://app.diagrams.net), in the browser or as a desktop program. Work in an empty folder.

[//]: # (folder: empty)

## 1. Draw and export

Save this as `orders.tvg.json`. Terraform code works in the same way.

[//]: # (file: orders.tvg.json)

```json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_instance.api", "tv_aws_rds_postgres.orders"],
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["tv_aws_rds_postgres.orders"]
}
```

```sh
gocasso draw --source orders.tvg.json --format drawio --title "Orders" --outfile orders
```

[//]: # (output)

```text
Wrote orders.drawio
```

## 2. Edit

Open `orders.drawio` in draw.io (File > Open) and change what you like. For instance:

- Drag the database to the right. Its line follows.
- Drag the VPC by its border. All that is in it comes along.
- Double-click "EC2 API" and type a better name.
- Add a note or a legend of your own.

Save it as `orders.drawio`, uncompressed or not.

## 3. Change the architecture

A cache is added. Change `orders.tvg.json`:

[//]: # (file: orders.tvg.json)

```json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_instance.api", "tv_aws_rds_postgres.orders", "aws_elasticache_cluster.sessions"],
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["tv_aws_rds_postgres.orders", "aws_elasticache_cluster.sessions"]
}
```

## 4. Bring your file up to date

First into another file, to look at it. You do not have to give `--title` again: the file remembers it.

```sh
gocasso draw --source orders.tvg.json --update orders.drawio --outfile new.drawio
```

Open `new.drawio`. The cache is in the private subnet, at a free place, and what you did is still there. The command may print notes about things that overlap now, or lines that found no good way.

If you like it, update the file itself:

```sh
gocasso draw --source orders.tvg.json --update orders.drawio
```

You have made a diagram that is arranged by you and kept current by gocasso.

## Good to know

- **What you deleted stays deleted.** `--restore-deleted` brings it back.
- **What is gone from the code is removed.** `--keep-removed` keeps it, faded.
- **A renamed resource is a new one.** The old one goes, with its place.
- **Do not duplicate the page to edit the copy.** Only the original is updated.

[Editing diagrams in draw.io](../workflows/drawio/editing.md) lists what is kept and what is not, [When code and drawing disagree](../workflows/drawio/conflicts.md) what the messages mean, and [A team workflow](../workflows/drawio/team.md) how to keep the file in a repository. [Example 09](https://github.com/0xnyn/gocasso/tree/main/examples/09-drawio-roundtrip) has a file before, edited and after.
