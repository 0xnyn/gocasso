---
title: "What is in a draw.io file"
sidebarTitle: "Export and what you get"
description: "Containers, shapes, IDs and lines of the exported file."
---

Use this to make a `.drawio` file, or if you script against one and want to know what draw.io will do with it.

```sh
gocasso draw --source examples/08-interactive-html-overlays/infra \
  --planfile examples/08-interactive-html-overlays/infra/plan.json \
  --graphfile examples/08-interactive-html-overlays/infra/graph.dot \
  --changes --format drawio --outfile changes.drawio
```

[//]: # (output)

```text
...
Wrote changes.drawio
```

`--format drawio` writes an uncompressed `.drawio` file. It has the same arrangement as the other formats, but it is made of objects to go on editing. With other formats in the same run, such as `--format drawio,png`, you get one file for each. Name it with `--outfile docs/architecture.drawio`; without an extension in the name, the provider is added, as in `architecture-aws.drawio`.

- **Containers nest.** Every subnet, zone and resource is a child of the box around it, at every level: move a VPC and all of it moves.
- **Scale.** The page is scaled so that icons have the size of draw.io's palette: 78 (AWS), 68 (Azure) and 50 (Google Cloud) pixels. What a user drags in afterwards matches.
- **IDs** come from addresses: `resource:aws_vpc.main`, `edge:resource:a->resource:b`, `cloud`, `title`, `footer`, `legend`; parts add `/icon`, `/step-3`, `/badge` or `/mark`. A second use of an ID gets `#2`. They do not depend on the layout.
- **Order.** Containers, then resources, then captions and badges, then lines with their labels.
- **Layers and pages.** There is one page, named Architecture, with one layer. Add more of your own.

## Shapes

The first that draw.io has is used: correction for the type (AWS), shape for the type, shape for the icon file, our icon embedded, blue rectangle.

An embedded picture is `data:image/png,<base64>`, without `;base64`, because a semicolon ends an entry of a style. The format has no way to share a picture, so a resource drawn three times has it three times. Native shapes cost nothing.

## Lines

Lines use draw.io's orthogonal style with the way points of the gocasso layout and fixed ends, so moving things in draw.io mostly keeps them clear of icons.

draw.io's router avoids only the two ends of a line. To let it route one again after a large move, select the line and choose *Arrange > Clear Waypoints*. A fixed end below an AWS icon is under the label, so that the line does not run through the text.

## Labels and marks

- Labels are the same as in the other formats. A label on two lines has a line break in it. `--use-tf-names` and `--use-resource-names` change them as for a picture, see [Labels, titles and sizes](../../guide/shape/labels.md).
- With `--changes`, `--drift` or `--cost`, each resource has a small mark as a part of its shape: `+`, `~`, `±`, `-`, `≠` or an amount. Its tooltip says what it means, such as "create", and a mark legend is added. `--marks` chooses which one, as on a picture: [Marks and the legend](../../guide/overlays/marks.md).
- A resource that gocasso assumes is there, such as the log group of a function, has a dashed frame.
- `--simplified` and `--detail` change what is in the file, as they do for a picture.

The file remembers the flags that shaped it, the marks among them, and [`--update` uses them again](./editing.md#the-file-remembers-how-it-was-drawn). `--no-timestamp` leaves the time out of the footer.

## What can go wrong

Some shapes of another program can show as empty squares: [what has been verified](./limits.md#what-has-been-verified).

## Next

- [Edit and re-export](./editing.md)
