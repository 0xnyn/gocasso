---
title: "Editing diagrams in draw.io"
sidebarTitle: "Edit and re-export"
description: "Write a .drawio file and bring it up to date without losing your edits."
---

`gocasso draw --format drawio` writes a file to go on editing in draw.io: native icons, containers that move with their content, lines that stay attached. [What is in the file](./file.md) has the details.

When the code changes, bring your edited file up to date instead of starting again:

[//]: # (skip: infra stands for your folder of Terraform code; the worked example below runs)

```sh
gocasso draw --source infra --format drawio --update docs/architecture.drawio   # replaces the file
gocasso draw --source infra --update docs/architecture.drawio --outfile new.drawio   # leaves it alone
```

`--update` implies the `drawio` format; if you give `--format`, it must include `drawio`. The options:

| Flag | Does |
|---|---|
| `--update <file>` | Brings that file up to date |
| `--update-existing` | Does the same if the `.drawio` file that `--outfile` names is there already, and draws it for the first time otherwise. `--outfile` needs an extension |
| `--keep-removed` | Keeps what is gone from the code, faded |
| `--restore-deleted` | Brings back what you deleted in draw.io |
| `--ignore-settings` | Does not use the [title and flags that the file remembers](#the-file-remembers-how-it-was-drawn) |
| `--update-force` | Goes on although the file [seems to be the diagram of another project](./conflicts.md#a-file-from-another-project) |

## A worked example

Two versions of a small system, an edit by hand, and an update. No draw.io is needed: a script writes what the editor would save.

[//]: # (folder: empty)

Before, the API writes to a bucket of invoices and publishes to a topic:

[//]: # (file: before.tvg.json)

```json before.tvg.json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_instance.api", "tv_aws_rds_postgres.orders"],
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["tv_aws_rds_postgres.orders", "aws_s3_bucket.invoices", "aws_sns_topic.pager"]
}
```

After, there is a cache, the topic is gone and the bucket is renamed to `receipts`:

[//]: # (file: after.tvg.json)

```json after.tvg.json
{
  "tv_aws_users.customers": ["aws_alb.web"],
  "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
  "aws_subnet.public": ["aws_alb.web"],
  "aws_subnet.private": ["aws_instance.api", "tv_aws_rds_postgres.orders", "aws_elasticache_cluster.sessions"],
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["tv_aws_rds_postgres.orders", "aws_s3_bucket.receipts", "aws_elasticache_cluster.sessions"]
}
```

Save this as `edit.py`: it stands in for the person in the editor. It moves the bucket down, colours the database blue, relabels the server, adds a yellow note with a line to the bucket, and deletes the customers.

[//]: # (file: edit.py)

```python edit.py
import sys
import xml.etree.ElementTree as ET

tree = ET.parse(sys.argv[1])
page = tree.getroot().find("diagram/mxGraphModel/root")
cell = {c.get("id"): c for c in page.iter() if c.get("id")}

# Drag the bucket 60 down.
place = cell["resource:aws_s3_bucket.invoices"].find("mxGeometry")
place.set("y", str(float(place.get("y")) + 60))

# Fill the database in another colour, and give the server another label.
database = cell["resource:aws_rds_postgres.orders"]
database.set("style", database.get("style").replace("fillColor=#C925D1", "fillColor=#0B5CAD"))
cell["resource:aws_instance.api"].set("value", "API, owned by team Orders")

# Add a note, and a line from it to the bucket.
note = ET.SubElement(page, "mxCell", {
    "id": "note-1", "value": "Audited in March", "parent": "1", "vertex": "1",
    "style": "shape=note;whiteSpace=wrap;html=1;fillColor=#FFF2CC;strokeColor=#D6B656;fontSize=17;"})
ET.SubElement(note, "mxGeometry", {"x": "600", "y": "700", "width": "150", "height": "80", "as": "geometry"})
line = ET.SubElement(page, "mxCell", {
    "id": "line-1", "value": "see", "parent": "1", "edge": "1", "style": "endArrow=classic;html=1;",
    "source": "note-1", "target": "resource:aws_s3_bucket.invoices"})
ET.SubElement(line, "mxGeometry", {"relative": "1", "as": "geometry"})

# Delete the customers, and the line at them, as draw.io does.
for name in ["resource:tv_aws_users.customers", "edge:resource:tv_aws_users.customers->resource:aws_alb.web"]:
    page.remove(cell[name])

tree.write(sys.argv[1], encoding="unicode")
```

**1. Export, then edit.**

```sh
gocasso draw --source before.tvg.json --title "Orders" --outfile orders.drawio
python3 edit.py orders.drawio
```

![The graph before the change, as gocasso draws it](../../img/drawio/before.png)

**2. Update.** The title does not have to be given again: the file remembers it. Here the result goes to another file, so `orders.drawio` stays as it was. Without `--outfile` the edited file is replaced.

```sh
gocasso draw --source after.tvg.json --update orders.drawio --outfile updated.drawio
```

[//]: # (output)

```text
Note: orders.drawio remembers these settings, and they are used: --title Orders
Note: deleted by hand and left out; --restore-deleted brings them back: resource:tv_aws_users.customers, edge:resource:tv_aws_users.customers->resource:aws_alb.web
Note: lines of yours that lost an end: line-1
Note: cloud and note-1 overlap
Wrote updated.drawio
```

![The graph after the change, as gocasso draws it. The updated file keeps your arrangement instead](../../img/drawio/after.png)

**3. What happened.**

```sh
grep -c 'value="API, owned by team Orders"' updated.drawio   # your label
grep -c 'fillColor=#0B5CAD' updated.drawio                   # your colour
grep -c 'Audited in March' updated.drawio                    # your note
grep -c 'id="resource:aws_elasticache_cluster.sessions"' updated.drawio
grep -c 'id="resource:tv_aws_users.customers"' updated.drawio || true
grep -c 'id="resource:aws_s3_bucket.invoices"' updated.drawio || true
```

[//]: # (output)

```text
1
1
1
1
0
0
```

| Edit or change | After the update |
|---|---|
| Your label, colour and note | Kept |
| The new cache | Added inside the private subnet, which grows to hold it |
| The customers that you deleted | Stay deleted |
| The topic that is gone from the code | Removed, with its line |
| The bucket that was renamed | The old one is removed and `receipts` is added in the layout's place: your move is lost |
| Your line to the old bucket | Kept, with a loose end where the bucket was |
| The AWS cloud, grown to the right | Now overlaps your note, which is not moved for you |

[When code and drawing disagree](./conflicts.md) shows the flags that change this.

## What is kept

| You | After an update |
|---|---|
| Moved a resource or a container | It stays there |
| Resized a container | It keeps that size, and grows only if something new does not fit |
| Changed a colour, font or other style | That entry stays; others still follow the code |
| Wrote another label | It stays, even if the name in the code changes |
| Rerouted a line, or connected it to something else | It stays |
| Put a resource in another container or in a group | It stays there, unless the code moves it to another network |
| Added notes, shapes, lines, layers, pages | Never changed or removed |
| Deleted a resource | It stays deleted |

| The code | After an update |
|---|---|
| Has a new resource | It is added in its container, at a free place |
| Lost a resource | It is removed, with its lines. As an option it is kept, faded |
| Moved a resource to another container | It moves there |
| Gives another label or icon | It is updated, unless you changed that one yourself |

Your notes in a container that is gone move to the container around it, and stay where they are on the page. A line you drew to a resource that is gone keeps a loose end there.

### How places are decided

The layout arranges each container as a whole. If you moved or resized anything directly in a container, or drew something in it, **everything in that container stays where it is**, and new resources go to a free place. A container in which you changed nothing takes the new arrangement, so it can look different after an update, but the containers in it that you did arrange stay arranged.

A container that grows pushes away what is to the right of it and below it, except what you placed yourself. So things can overlap; the update lists what does.

A line you did not touch gets the new route if its ends are where the new layout has them. Otherwise its route is stretched, or if that is impossible draw.io finds one, which can run through icons.

## The file remembers how it was drawn

A draw.io file that gocasso writes remembers the flags that shaped it, and `--update` uses them again, so an update needs only the source: `--title`, `--detail` or `--simplified`, `--use-tf-names`, `--use-resource-names`, `--fontsize`, `--iconsize`, `--layout`, `--no-timestamp`, `--group-by`, `--annotate`, `--compat`, `--correction`, `--redact`, `--changes`, `--drift` with `--state`, `--cost` and `--marks`. gocasso says which of them it used:

```sh
gocasso draw --source after.tvg.json --update updated.drawio
```

[//]: # (output)

```text
Note: updated.drawio remembers these settings, and they are used: --title Orders
...
```

- **The command line wins.** A flag that you give replaces the remembered one, and is remembered from then on. `--title ""` goes back to no title. Any of `--changes`, `--drift` and `--cost` replaces all three.
- **`--ignore-settings`** uses only the flags of the command.
- **Files** of `--annotate`, `--state` and `--cost` are remembered by their name in the working directory, and also looked for beside the diagram. If one is gone, or was elsewhere, the update stops with exit code 2: give the flag again, or `--ignore-settings`.
- **A title that you edited in draw.io stays**, like any label.

If nothing but the time in the footer would change, the file is not rewritten, and gocasso prints that it is up to date:

```sh
gocasso draw --source after.tvg.json --update updated.drawio
```

[//]: # (output)

```text
...
updated.drawio is up to date
```

`--no-timestamp` leaves the time out of the footer altogether.

## How it knows what you changed

Each file contains the last export, in compressed form, as custom data of the page: *Edit > Edit Data* with nothing selected shows it as `gocassoSnapshot`. An update compares three versions of each property: last export, your file, new export. What differs between the first two is yours. There is no other file to keep.

If you delete that data, or the file is from a gocasso that did not write it, everything counts as yours: places, sizes and styles stay, labels are updated, and deleted resources come back once.

## Updating from a graph file

A `drawio` file can be edited and later brought up to date with `--update`, see [Editing diagrams in draw.io](./editing.md):

[//]: # (file: shop.tvg.json)

```json shop.tvg.json
{ "aws_alb.web": ["aws_instance.app"] }
```

```sh
gocasso draw --source shop.tvg.json --format drawio --outfile shop.drawio
```

```sh
gocasso draw --source shop.tvg.json --update shop.drawio
gocasso draw --source shop.tvg.json --update shop.drawio --outfile new.drawio
```

The first leaves `shop.drawio` as it is, since nothing changed. With `--outfile` the result goes there, as do the other formats of the run, and `shop.drawio` is not touched.

## What can go wrong

An update stops, and changes nothing, if the file seems to be from another project, is a picture or a PDF, or remembers a file that is gone. [When code and drawing disagree](./conflicts.md#errors) has the errors.

## Next

- [When code and drawing disagree](./conflicts.md)
- [A team workflow](./team.md)
