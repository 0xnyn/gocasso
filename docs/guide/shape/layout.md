---
title: "Layout engines"
description: "Choose how the diagram is arranged, and what to expect of it."
---

Use this when the arrangement is hard to read, or when a large diagram runs out of time.

```sh
gocasso draw --source architecture.tvg.json --layout dot
```

![A web shop on AWS](../../img/examples/02.png)

## The engines

`--layout` chooses the engine; `gocasso doctor` lists those that yours has.

| `--layout` | What it is | In the program |
|---|---|---|
| `layered` (default) | Our own engine, in plain Go without a library | Always |
| `dot` | Runs an installed Graphviz | Always |
| `elk` | elk-go, a port of ELK. EPL-2.0 | Only if built with `-tags elk` |
| `graphviz` | Graphviz 12.1.2 as WebAssembly, one layout at a time. EPL-1.0 | Only if built with `-tags graphvizwasm` |

[Installation](../start/install.md#other-layout-engines) shows how to build with the tags. After any engine, captions are put in place and every line is routed again that has no route, crosses a caption, or runs through a box it has nothing to do with.

## Rules for all pictures

`layered` and `elk` follow these; `graphviz` and `dot` do not.

- zones and regions of one parent, up to five, are always in a row;
- so are up to five containers whose networks are joined by peerings, with the hub in the middle;
- edges between accounts, networks and numbered copies do not count for the ranking. Those between subnets or logical groups do, unless they go in circles. Leaving these out as well has to make the picture clearly better;
- a page that is more than 1.6 times as high as wide, and higher than 2,400 points, may get a second column: a part of the cloud, a project, a network or the page goes on there. Tiers with lines from one to the other stay in one column. `layered` can also move a single box to the side, such as the shared services or the users. Zones and subnets are never divided;
- in `layered`, zones with the same content (types and names, without numbers and address ranges) have it in the same order, or in that of the mirror image, unless that makes the page more than 10% larger or adds more than two crossings and 15%;
- zones and regions in a row are in the order of their names, unless that makes the page more than 10% larger or adds more than two crossings and 10%;
- our router draws the edges that have no route: in `layered`, all of them. It searches a grid of tracks beside the boxes. Unrelated boxes are closed to it; bends, crossings, captions and running beside another line cost. So does running along the border of a container, closer to it than 12 points.

Lines are not bundled: each has its own way from end to end.

Where lines cross, they do so at right angles, and no bend of either is there. There are no small bridges at crossings.

## Time limit

`--timeout` limits the drawing too. After four fifths of it the layout ends with the best picture it has; the rest is for writing the files. You are then told "Layout simplified to meet the time limit": lines that had no way yet are straight, whatever is in between, and labels are in the middle of their lines, so the picture depends on how fast the machine is. `dot`, `elk` and `graphviz` have no picture before they are done, and return an error instead. A file that is not finished when all of the time is over is an error too.

## What can go wrong

- `--layout dot` needs an installed Graphviz.
- A very large graph: try [less detail](./detail.md) or a longer `--timeout`.

## Next

- [Large diagrams](../../examples/15-large-diagrams.md), example 15
- [How much to show](./detail.md)
- [Edit the result in draw.io](../../workflows/drawio/editing.md)
