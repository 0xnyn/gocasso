---
title: "A team workflow"
description: "Keep the .drawio file in the repository, bring it up to date when the code changes, and review it in pull requests."
---

Use this when one arranged diagram should live next to the code and stay current. The `.drawio` file is committed, a picture is drawn beside it, and one command keeps both.

## One command

With `--update-existing` it exports the first time, and updates from then on. `--format drawio,png` with `--outfile docs/architecture.png` writes `docs/architecture.drawio` and the picture.

[//]: # (folder: empty)

[//]: # (file: infra/architecture.tvg.json)

```json infra/architecture.tvg.json
{
  "aws_alb.web": ["aws_instance.api"],
  "aws_instance.api": ["tv_aws_rds_postgres.orders"]
}
```

[//]: # (file: diagram.sh)

```bash diagram.sh
#!/usr/bin/env bash
set -euo pipefail
export SOURCE_DATE_EPOCH=0   # the same source gives the same files
mkdir -p docs
gocasso draw --source infra/architecture.tvg.json --title "Orders" \
  --update-existing --format drawio,png --outfile docs/architecture.png
```

```sh
bash diagram.sh
cp docs/architecture.drawio first.drawio
bash diagram.sh
cmp first.drawio docs/architecture.drawio && echo "unchanged"
```

[//]: # (output)

```text
Wrote docs/architecture.drawio
Wrote docs/architecture.png
docs/architecture.drawio is up to date
Wrote docs/architecture.png
unchanged
```

For Terraform code, use `--source infra`. Set `SOURCE_DATE_EPOCH`, or the time in the footer changes the files on every run. Run it from the top of the repository each time, as the footer names the source as you give it.

## Working in pull requests

1. Change the code and run `diagram.sh`.
2. Open `docs/architecture.drawio` in draw.io, arrange what is new and save.
3. Run `diagram.sh` again. The first update after an edit rewrites the file, to record what you changed, so commit it after this run.
4. Commit the code, the `.drawio` file and the picture together.

A reviewer reads the picture and, if it matters, opens the file. The XML itself is hard to read in a diff.

<Warning>
`docs/architecture.png` is drawn from the source, with gocasso's own layout, not from your `.drawio` file. To show your arrangement, export a picture from draw.io. gocasso does not merge two people's edits of one file either: let one person edit at a time, and after a Git conflict take one version and run the update again.
</Warning>

## Refreshing it by itself

The script can run wherever gocasso is installed, in a [pre-commit hook or a pipeline](../ci/keep-current.md), which can fail when the committed files are out of date. The hooks of the repository and the GitHub action already update a `.drawio` file that is there, and keep what was edited in it.

[Comment the diagram on a pull request](../ci/pull-request.md) shows the pictures in the review.

## What can go wrong

- An update of a file that another project made is [refused](./conflicts.md#a-file-from-another-project).
- A file that the diagram remembers, such as an annotation file, has to be committed with it, or the update [stops](./conflicts.md#errors).
- [Two people's edits](#working-in-pull-requests) of one file are not merged.

## Next

- [Limits and tips](./limits.md)
