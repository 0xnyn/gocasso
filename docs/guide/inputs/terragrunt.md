---
title: "Terragrunt"
description: "Draw one unit, or a folder of units as one diagram."
---

Use this when `--source` is a folder with a `terragrunt.hcl`, in it or below it. You need Terragrunt 0.50 or later and Terraform or OpenTofu.

```sh
gocasso draw --source ./live
```

![Five Terragrunt units as one architecture](../../img/examples/16.png)

## One unit and several

A folder with a `terragrunt.hcl` is planned as one unit. If folders below it have one too, each folder with a `terragrunt.hcl` that names or has Terraform code is a unit; a file that only others include is none.

Several units are drawn as [one diagram](./stacks.md): each is planned by itself, in the order of their dependencies, and resources are linked by what goes from the outputs of one unit into the inputs of another. They keep their addresses. A unit that fails is a placeholder.

## The options

`--varfile` counts for all units, `--mockcreds` works with Terragrunt too, and `--parallel` says how many units to plan at once ([several root modules](./stacks.md)).

`--workspace` and `--upgrade` have no effect.

## What can go wrong

- A dependency needs `mock_outputs`, as nothing is deployed where gocasso plans. The message names the block, the file and the outputs to add.
- `--in-place` is not available for Terragrunt.
- [What is understood in terragrunt.hcl](./stacks.md#what-is-understood-in-terragrunt-hcl)

## Next

- [Example 13](../../examples/13-terragrunt.md)
- [Several root modules](./stacks.md)
- [Plan files](./plan-file.md)
