---
title: "A plan file"
description: "Draw from plan files, with no engine and no credentials."
---

Use this where a plan was made already, such as in a pipeline, or for code that you do not trust: drawing from files runs nothing.

```sh
terraform plan -out=tfplan.bin
terraform show -json tfplan.bin > plan.json
terraform graph > graph.dot
gocasso draw --source . --planfile plan.json --graphfile graph.dot
```

`--source` must name the folder of the code that the files were made from, as the code has names and references that a plan lacks; `.` is right if that is the current one. No engine runs. Modules that are not on disk are still downloaded.

![Bookings on Azure, drawn from plan files](../../img/examples/04.png)

## The options

- `--planfile` is the output of `terraform show -json`, and `--graphfile` that of `terraform graph`. Both need `--source`.
- Files in UTF-16 or with a byte order mark, as `>` writes them in Windows PowerShell 5, are read too; so are graph files.
- `--varfile` and `--workspace` have no effect, as the plan is made already.
- `--changes`, `--state` with `--drift` and `--cost` add [facts to the picture](../overlays/plan-changes.md).

## What can go wrong

- `plan.json` has secrets in clear: treat it as one.
- With a graph file from OpenTofu, links through variables, locals and outputs are missing.
- The messages for broken files are in [Troubleshooting](../help/troubleshooting.md#plan-files).

## Next

- [Example 05](../../examples/05-plan-file-ci.md) draws from plan files, and [example 04](../../examples/04-terraform-azure.md) is the Azure project above
- [Draw in a pipeline](../../workflows/ci/index.md)
- [Plan changes](../overlays/plan-changes.md)
- [Several root modules from plans](./stacks.md)
