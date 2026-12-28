---
title: "Limits and tips"
sidebarTitle: "Limits and tips"
description: "What is kept and what is not, what has been verified, large diagrams, icons and fonts."
---

## Limits

- **Renaming a resource in the code** makes it another one: the old is removed and the new added, `moved` blocks included. Its place is lost.
- Copies you make of a resource are your own shapes. They are not updated.
- The file must be a `.drawio` file, compressed or not. A `.drawio.png`, `.drawio.svg`, PDF or other export is refused, with advice to export it as XML.
- Only the page made by gocasso is updated. If you duplicate it, the original is.
- Moving something back to its old place does not undo "placed by hand". To start again, export to a new file.
- gocasso draws from the source, not from a `.drawio` file. It cannot turn your arrangement into a PNG or SVG.
- `--update` refuses a file that [seems to be the diagram of another project](./conflicts.md#a-file-from-another-project), but cannot tell two projects with the same resource names apart.

## What has been verified

The tests check the structure of the files, and fourteen update scenarios. The files were also loaded in draw.io's web viewer, which knew every stencil, kept the way points and moved the content of containers with them. Nobody has yet opened, edited and saved one in the draw.io editor, in the desktop program, or in another tool that reads `.drawio` files, such as an editor extension or a wiki plugin. After your first export, check that:

- no icon is an empty square;
- dragging a VPC by its border takes everything in it along;
- saving, then updating, keeps what you changed.

Nine files were also exported with the draw.io application itself and compared with gocasso's own pictures: AWS, Azure and Google Cloud, a large diagram, plan changes, costs, flows and an updated file. Shapes, nesting, lines, labels, marks and legends are the same. Two things look different: draw.io uses its own icons, and lines on a coloured background have no white edge.

![On the left gocasso's picture, on the right the same file exported by draw.io](../../img/drawio/editor-flows.png)

## Tips

- **Big diagrams.** Draw less first: `--simplified` or `--detail services` work for draw.io too, and a smaller file is easier to arrange. The file remembers `--detail` and `--simplified`, so updates keep the level.
- **Icons.** Types without a shape in draw.io are embedded pictures, which make the file larger. Most types of AWS, Azure and Google Cloud have a native one.
- **Fonts.** The file names no font, so draw.io uses its default. A label can be a little wider or narrower than in gocasso's pictures.
- **Arrange whole containers.** Once you move something in a container, the others in it stay where they are. New resources go to a free place, so leave some room.
- **Compare before replacing.** Add `--outfile new.drawio` to an update to look first.

## Next

- [Edit and re-export](./editing.md)
