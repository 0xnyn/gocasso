---
title: "draw.io"
sidebarTitle: "Overview"
description: "Export a diagram, edit it by hand, and keep your edits when the code changes."
---

gocasso arranges a diagram by itself. When the arrangement is not the one you want, or other people should be able to change the drawing, export it to draw.io, arrange it there, and let gocasso bring your file up to date when the code changes.

![An exported diagram, as gocasso draws it](../../img/drawio/before.png)

The first command writes the file. The second brings it up to date after you have edited it.

[//]: # (skip: the file names stand for your own; the pages below have commands that run)

```sh
gocasso draw --source architecture.tvg.json --format drawio
gocasso draw --source architecture.tvg.json --update architecture-aws.drawio
```

The file remembers the title and the other flags that shaped it, so an update needs only the source.

A file made from Terraform code or a graph file is named `architecture-<provider>.drawio` unless `--outfile` says otherwise.

<CardGroup cols={2}>
  <Card title="Why export to draw.io" href="/workflows/drawio/why">
    When to use it, and when something else is better
  </Card>
  <Card title="Export and what you get" href="/workflows/drawio/file">
    Shapes, containers, labels, marks and IDs
  </Card>
  <Card title="Edit and re-export" href="/workflows/drawio/editing">
    What `--update` keeps and what follows the code, with a worked example
  </Card>
  <Card title="When code and drawing disagree" href="/workflows/drawio/conflicts">
    Removed, deleted and renamed resources, and what the messages mean
  </Card>
  <Card title="A team workflow" href="/workflows/drawio/team">
    Keep the file in the repository and refresh it when the code changes
  </Card>
  <Card title="Limits and tips" href="/workflows/drawio/limits">
    What is verified, large diagrams, fonts and icons
  </Card>
</CardGroup>

For a step-by-step tour with draw.io open, do the tutorial [Edit a diagram in draw.io](../../tutorials/editing-in-drawio.md).
