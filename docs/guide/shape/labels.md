---
title: "Labels, titles and sizes"
description: "Set the title, the sizes and what the labels say."
---

Use this when a picture has the right content but the wrong words or sizes.

```sh
gocasso draw --source shop.tvg.json --title "Shop" --fontsize 36
```

![A diagram with labels and numbered steps](../../img/examples/06.png)

## Look

| Flag | Meaning |
|---|---|
| `--title` | Wins over the title in an annotation file |
| `--fontsize`, `--iconsize` | In points, from 6 to 400 |
| `--use-tf-names` | Label resources with their Terraform address |
| `--use-resource-names` | Label them with their service and their name in the code |

An annotation file can set the title and the label of each node too: [annotations](./annotations.md).

## Labels that are too long

- It may take three lines instead of two. On Google Cloud's cards, which are as wide as they need to be, it is one line for the type and one for the name.
- The type is shortened before the name, and both in the middle.
- If two different labels would still look the same, they show the part in which they differ.
- If two different resources anywhere in the diagram have the same label, as the certificates of `module.acm` and `module.acm_alb` had, the shortest part of the address that tells them apart follows in brackets: a module, the name, the key, or else the type. `ACM Certificate (acm)`, `ACM Certificate (acm_alb)`.
- Copies of one resource have the same label if they are in different containers, which tell them apart. In one container they get their number: `EC2 Worker (#1)`.
- A label that the user wrote stays as it is, even if another is the same.
- The description in SVG and the search of the page have the whole label.

## What can go wrong

- Two resources with one label: the shortest part of the address that tells them apart follows in brackets. `--use-tf-names` shows whole addresses.
- Characters that the bundled font does not have: [other scripts](../output/pictures.md#other-scripts).

## Next

- [Example 06](../../examples/06-annotations.md), labels and numbered steps
- [Annotations](./annotations.md)
- [Layout engines](./layout.md)
