---
title: "When code and drawing disagree"
description: "Removed, deleted and renamed resources, the two flags that change what happens, and what each message means."
---

An update takes your side for what you changed and the code's side for what it changed. These are the cases where that is not obvious.

## Removed from the code, or deleted by you

| Case | By default | With a flag |
|---|---|---|
| The code no longer has a resource | It is removed, with its lines | `--keep-removed` keeps it at 35 % opacity, with its lines |
| You deleted a shape that the code still has | It stays deleted, on every later update too | `--restore-deleted` brings it back, at its old place |
| Both at once | Each rule applies | Both flags can be given together |

A faded resource that is still gone on the next update, without `--keep-removed`, is removed then. If the resource comes back in the code, it is drawn normally again.

**Set up the files for the commands below.** The same as in the [worked example](./editing.md#a-worked-example), in short: a diagram with a topic, in which the users were deleted by hand, and code where the topic is gone.

[//]: # (folder: empty)

[//]: # (file: before.tvg.json)

```json before.tvg.json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["aws_sns_topic.pager"]
}
```

[//]: # (file: after.tvg.json)

```json after.tvg.json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_alb.web": ["aws_instance.api"]
}
```

[//]: # (file: delete.py)

```python delete.py
import sys
import xml.etree.ElementTree as ET

tree = ET.parse(sys.argv[1])
page = tree.getroot().find("diagram/mxGraphModel/root")
for cell in list(page):
    if "tv_aws_users.customers" in cell.get("id", ""):
        page.remove(cell)
tree.write(sys.argv[1], encoding="unicode")
```

```sh
gocasso draw --source before.tvg.json --outfile orders.drawio
python3 delete.py orders.drawio
```

```sh
gocasso draw --source after.tvg.json --update orders.drawio --outfile kept.drawio --keep-removed
grep -c 'id="resource:aws_sns_topic.pager"' kept.drawio
```

[//]: # (output)

```text
...
1
```

```sh
gocasso draw --source after.tvg.json --update orders.drawio --outfile restored.drawio --restore-deleted
grep -c 'id="resource:tv_aws_users.customers"' restored.drawio
```

[//]: # (output)

```text
...
1
```

## Renamed resources

gocasso finds a shape again by its address. A resource that you rename in the code, with a `moved` block or without, is a new one: the old shape is removed, the new one is added, and your place, style and label for it are not carried over. Your own lines to it keep a loose end. To keep the look, rename in the code first, update, and arrange the new shape once; or keep the old one faded with `--keep-removed` while you copy the style across.

## A file from another project

Updating a diagram with another project would remove every resource that it has, so `--update` refuses, with exit code 2, a file that seems to be one. It does so if none of the resources in the file is in the new diagram, or if fewer than 1 in 10 of them are and the source that the file records has another name. Resources are compared by type and name, without module and index. A project that only grew or shrank is not refused. If it is the right file, give `--update-force`:

[//]: # (exit: 2)

```sh
echo '{"google_compute_instance.web": ["google_sql_database_instance.orders"]}' > other.tvg.json
gocasso draw --source other.tvg.json --update orders.drawio --outfile other.drawio
```

[//]: # (output)

```text
...
Error: orders.drawio was not updated, because it looks like the diagram of another project: none of its 3 resources (aws_alb.web, aws_instance.api, aws_sns_topic.pager) is among the 2 that would be drawn (google_compute_instance.web, google_sql_database_instance.orders), compared by type and name. If it is the right file, use --update-force
...
```

## What the messages mean

An update prints a note for what you may want to look at. Which ones there are depends on the arrangement.

| Message | Means | Do |
|---|---|---|
| `deleted by hand and left out; --restore-deleted brings them back: ...` | These are in the code, and you deleted them | Nothing, or add `--restore-deleted` once |
| `lines that draw.io routes anew, as their way no longer fits: ...` | An end of the line has moved too far for the old bends. draw.io finds a way, which can run through an icon | Open the file and tidy those lines |
| `lines of yours that lost an end: ...` | A line that you drew went to a shape that is gone. Its end is loose | Connect it again or delete it |
| `cloud and note-1 overlap` | A box has grown into something that you placed. Nothing of yours is pushed aside | Move one of them |
| `... does not say what was exported last time, so all places and styles in it are kept as if made by hand` | The data that gocasso keeps in the file is missing or damaged | Nothing. Labels are updated, and deleted resources come back once |

The names are the IDs of the shapes, see [IDs](./file.md). `--debug` also prints how many resources were added, removed and moved.

## Errors

| Error | Exit code | Cause |
|---|---|---|
| `--keep-removed, --restore-deleted, --update-force and --ignore-settings require --update` | 2 | One of these flags without `--update` |
| `--update-existing requires --outfile with the ending of a format, ...` | 2 | `--update-existing` without a file name |
| `... was not updated, because it looks like the diagram of another project` | 2 | [See above](#a-file-from-another-project). `--update-force` goes on |
| `... cannot be updated: it is a PNG picture ...` (also JPEG, SVG, PDF, HTML, ZIP) | 2 | A `.drawio.png`, `.drawio.svg` or other export with the diagram inside is not updated. Open it in draw.io, choose File > Export as > XML, and update that file |
| `... was drawn with --annotate ..., and there is no such file in this folder or beside the diagram` (also `--state`, `--cost`) | 2 | A remembered file is missing. Give the flag with the file, or `--ignore-settings` |
| `--update requires drawio among --format` | 2 | A `--format` without `drawio` |
| `read the file to update: ...` or `... is empty` | 1 | The file is missing or empty. For the first run, leave out `--update` |
| `draw.io file was not made by gocasso` | 1 | No page of the file was made by gocasso |
| `more than one page was made by gocasso` | 1 | The file has two copies of gocasso's page. Keep one |
| `it was written by a newer gocasso` | 1 | Update gocasso |

## Next

- [A team workflow](./team.md)
