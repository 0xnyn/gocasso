---
title: "Configuration file"
description: "gocasso.yml and terravision.yml: what gocasso reads by itself from your source folder."
---

A folder with code can carry a `gocasso.yml` or a `terravision.yml`. gocasso reads it without any flag: it is the only configuration file, and holds [annotations](./annotation-format.md) and, in `gocasso.yml`, the section `stack` and the setting `redact`. Settings of a run are [flags](./cli/gocasso.md) and [environment variables](./environment.md).

## Where it is found

| Source | File |
|---|---|
| Folder with code, also with plan files | `terravision.yml` and `gocasso.yml` in that folder, by exactly these names. Other names, such as `terravision.yaml`, and files in modules are not looked for |
| Any | The file that `--annotate` names |
| `tfdata.json` | None: it is drawn as it was recorded, and `--annotate` gives a warning |

If there are several, the files are joined: lists and entries of each count. Where two set one thing, such as the title or the label of a node, `--annotate` wins over `gocasso.yml`, and that over `terravision.yml`. A warning says so if a folder has both. A section `stack` in `gocasso.yml` is for [stacks](../guide/inputs/stacks.md) and no annotation. With `--compat terravision` there is no `gocasso.yml`, and `--annotate` replaces the file in the folder. `--title`, `--fontsize` and `--iconsize` win over any file. [Suggestions of a language model](../workflows/ai/suggestions.md) come last.

## The keys

The top level of the file:

| Section | Holds | For a [graph file](./graph-format.md) |
|---|---|---|
| `format` | `0.1`, `0.2` or `0.3`. Write `0.3` | The same |
| `title` | The heading | The same |
| `fontsize`, `iconsize` | Size of labels and icons in points | The same |
| [`add`](./annotation-format.md#add) | New nodes, each with its attributes or `{}` | Refused: change the graph |
| [`connect`](./annotation-format.md#connect) | New arrows; for a box, what is in it | Only labels arrows that are there |
| [`disconnect`](./annotation-format.md#disconnect) | Arrows to leave out | Refused |
| [`remove`](./annotation-format.md#remove) | A list of nodes to leave out | Refused |
| [`update`](./annotation-format.md#update) | Labels, texts on arrows, address ranges | The same |
| [`flows`](./annotation-format.md#flows) | Numbered steps with a legend | The same |

`generated_by`, in files that `--ai-annotate` writes, says which model made them and has no effect.

| Key | Holds |
|---|---|
| `stack` | In `gocasso.yml`: the root modules of a [stack manifest](./stack-manifest.md) |
| `redact` | In the `gocasso.yml` of the source folder: `strict` or `standard`, as `--redact`; see [Secrets and redaction](../guide/overlays/secrets.md#strict-mode). It counts in every profile. `--redact` and `GOCASSO_REDACT` win over it, and another value is an error |

The names have to be exactly these. If a folder has both `terravision.yml` and `gocasso.yml`, they are joined with a warning: sections and lists of both count, and where both set the same thing, `gocasso.yml` wins. `--annotate` is joined with the result in the same way, and wins over both. A section `stack` and the setting `redact` in `gocasso.yml` are left out here.

With the corrections switched off, any name counts that ends in `terravision.yml`, there is no `gocasso.yml`, a file in a module replaces that of the source (`KW-41`), and `--annotate` replaces instead of joining (`KW-37`). `--compat terravision` switches off both.

## Next

- [Annotations in a guide](../guide/shape/annotations.md)
- [Annotation file format](./annotation-format.md)
