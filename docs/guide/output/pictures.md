---
title: "Pictures and PDF"
description: "The formats, their names, sizes and limits."
---

Use this to choose what `draw` writes and where.

## draw

```sh
gocasso draw --source shop.tvg.json
gocasso draw --source shop.tvg.json --format svg,pdf,drawio --title "Shop" --outfile shop
gocasso draw --source shop.tvg.json --outfile shop.svg
```

The first writes `architecture.png`; the second `shop.svg`, `shop.pdf` and `shop.drawio`; the third `shop.svg`.

![A three-tier web application on Google Cloud](../../img/raster-gcp-three-tier.png)

## Names of files

| | From a graph file | From Terraform, for AWS |
|---|---|---|
| No `--outfile` | `architecture.png` | `architecture-aws.png` |
| `--outfile docs/shop` | `docs/shop.png` | `docs/shop-aws.png` |
| `--outfile docs/shop.svg` | `docs/shop.svg` | `docs/shop.svg` |

The extension of a format leaves out the provider, and chooses the format if `--format` is not given. Other formats of the run get the same name with their own extension: `draw --outfile a.svg --format png` writes `a.png`, and `html --outfile a.svg` writes `a.html`. Any other ending is part of the name: `a.xyz` becomes `a.xyz.png`. The folder must exist.

## Formats

`svg`, `png` (used if none is given), `jpg`, `jpeg`, `gif`, `bmp`, `tif`, `tiff`, `pdf`, `drawio` and `html`. One layout serves all formats of a run. `--scale 3` makes pictures of pixels larger; 2 is usual.

A `drawio` file can be edited and later brought up to date with `--update`: see [draw.io](../../workflows/drawio/editing.md). `--format html` is the [interactive page](./html.md).

| Format | What you get |
|---|---|
| `png`, `bmp`, `tif`, `tiff` | Every pixel as drawn |
| `jpg`, `jpeg` | Quality 92; some noise around text, and often larger than PNG |
| `gif` | The 256 most frequent colours, without dithering |
| `pdf` | One page of the size SVG is first shown at. Selectable text, an embedded part of the font, each icon once. A drawing of more than 28,800 points is made smaller, because viewers accept pages of up to 14,400 |

**Size.** `--scale` is relative to the size at which SVG is first shown. The default is 2, one pixel a point: labels are 28 pixels high and stay sharp on dense screens. More than 100 megapixels is an error that names a scale that fits, as is a side of more than 65,535 pixels in JPEG or GIF.

**Limits**

- See [Other scripts](#other-scripts) for characters that the font does not have.
- Right-to-left text is supported, but a character without glyph splits a line into parts that are put in order separately.
- PDF files have no creation date, so that they stay the same. They have no tags for screen readers.

### Other scripts

The bundled Liberation Sans has Latin, Greek, Cyrillic and Hebrew letters. Fonts for Chinese, Japanese and Korean are larger than the program, so none is included.

| | What happens with other characters |
|---|---|
| Measuring | A wide character counts as a square, others as 0.6 of that, accents as nothing. Boxes get their size from this |
| SVG, HTML, draw.io | The viewer takes one of its fonts. In SVG the text has the measured length, so it stays in its box |
| PNG and other pixels, PDF | A font of the system, if there is one: Noto, Source Han Sans, Hiragino, PingFang, Microsoft YaHei, Malgun, Arial Unicode and others by the name of their file, in the usual folders. It is fitted into the measured space |
| No font found | A box for each character, and one message that names the scripts |

Limits:

- A picture with such characters can look different on another machine.
- In PDF they are shapes: not to be selected, searched or read aloud, because the licence of a system font may not allow embedding it.
- They are never bold, and emoji with colours become boxes.
- Real letters of scripts such as Arabic or Devanagari can be much narrower or wider than was assumed. They are squeezed to fit, or have space around them.
- Tested by eye on macOS with Chinese, Japanese, Korean and Thai. The folders for Linux and Windows are not tested.

## The footer and the same file twice

`--show` opens the first file.

The footer has the time of drawing. With `SOURCE_DATE_EPOCH` set, in seconds since 1970, the same source gives the same file every time. `--no-timestamp` leaves the time out of the footer.

## What can go wrong

- The folder of `--outfile` must exist.
- Very large pictures: see **Size** above.
- Characters shown as boxes: see [Other scripts](#other-scripts).

## Next

- [The interactive page](./html.md)
- [The graph as JSON](./graph-json.md)
- [Keep a diagram in the repository up to date](../../workflows/ci/keep-current.md)
