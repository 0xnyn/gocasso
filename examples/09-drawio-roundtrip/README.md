# Edit in draw.io, and keep the edits

Export a diagram, arrange it by hand in [draw.io](https://app.diagrams.net), and bring it up to date when the architecture changes, without losing what you did.

![The diagram that is exported](output/before.png)

## 1. Export

```sh
gocasso draw --source examples/09-drawio-roundtrip/before.tvg.json \
  --title "Orders" --format drawio,png --scale 1 \
  --outfile examples/09-drawio-roundtrip/output/before.drawio
```

Open `before.drawio` in draw.io. The icons are draw.io's own, a VPC takes its content along when you drag it, and lines stay attached.

## 2. Edit

You would do this by hand. Here a script writes what draw.io would save, so that the example can be repeated:

```sh
python3 examples/09-drawio-roundtrip/edit.py \
  examples/09-drawio-roundtrip/output/before.drawio \
  examples/09-drawio-roundtrip/output/edited.drawio
```

It moves the bucket, colours the database blue, calls the server "API, owned by team Orders" and adds a yellow note.

## 3. The architecture changes

[after.tvg.json](after.tvg.json) has a cache that [before.tvg.json](before.tvg.json) has not, and lacks the SNS topic. `--update` names the file that you edited:

```sh
gocasso draw --source examples/09-drawio-roundtrip/after.tvg.json \
  --title "Orders" --update examples/09-drawio-roundtrip/output/edited.drawio \
  --outfile examples/09-drawio-roundtrip/output/merged.drawio
```

Without `--outfile` the edited file itself is replaced.

## What came of it

Look at `merged.drawio`, or ask the file:

```sh
cd examples/09-drawio-roundtrip/output
grep -c 'value="API, owned by team Orders"' merged.drawio
grep -c 'Audited in March' merged.drawio
grep -c 'id="resource:aws_elasticache_cluster.sessions"' merged.drawio
grep -c 'id="resource:aws_sns_topic.pager"' merged.drawio || true
```

<!-- output -->
```text
1
1
1
0
```

| Edit or change | After the update |
|---|---|
| Moved bucket, blue database, new label, note | Kept |
| New cache | Added to its subnet |
| SNS topic that is gone | Removed with its line. `--keep-removed` keeps it, faded |

## The report

The update prints a note for what you may want to look at. Which ones there are depends on the arrangement:

| Note | Means |
|---|---|
| `lines that draw.io routes anew, as their way no longer fits: ...` | An end of the line has moved too far for the old bends. draw.io finds a way, which can run through an icon |
| `cloud and note-1 overlap` | A box has grown into something that you placed. Nothing of yours is pushed aside, so move one of them |

An update looks at one page and one export. [Editing diagrams in draw.io](../../docs/workflows/drawio/editing.md) says what else is kept, and what a renamed resource does.
