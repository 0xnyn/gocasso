---
title: "Why export to draw.io"
description: "When a hand arrangement is worth it, and when another tool fits better."
---

An automatic layout is made from the code. It does not know which service your readers care about most, which two things belong side by side, or what you want to write next to them. In draw.io you can say all of that, and gocasso can still keep the drawing current.

![An exported diagram, as gocasso draws it](../../img/drawio/before.png)

## What you gain

- **A drawing that is yours.** Move, resize, recolour and relabel. Add notes, shapes, lines, layers and pages.
- **Native objects, not a picture.** Most icons are draw.io's own, a VPC or subnet is a container that moves with its content, and lines stay attached to their ends.
- **No second source of truth.** `--update` compares what was exported last, your file and the new export, so a new resource appears in your drawing without your arrangement being lost. See [Edit and re-export](./editing.md).

## When something else is better

| You want | Use |
|---|---|
| A picture that is always the automatic one | `--format png`, `svg` or `pdf`: [Pictures and PDF](../../guide/output/pictures.md) |
| A title, labels, boxes of your own or numbered steps that survive every run without any editor | [Annotations](../../guide/shape/annotations.md): a file beside the code, so it can be reviewed like code |
| To search and inspect a large diagram | [The interactive HTML page](../../guide/output/html.md) |
| Fewer boxes | [How much to show](../../guide/shape/detail.md) |

The two can be combined: put what must always be there into an annotation file, and arrange by hand in draw.io only what is taste.

## What it costs

A draw.io file is a second file to look after. A rename in the code loses that resource's place, a file is updated from one source at a time, and gocasso cannot turn your arranged file into a picture: it draws from the source, not from the `.drawio` file. [Limits and tips](./limits.md) has the details.

## Next

- [Export and what you get](./file.md)
