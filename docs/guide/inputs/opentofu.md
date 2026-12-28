---
title: "OpenTofu"
description: "Plan and draw with tofu instead of terraform."
---

Use this when your code is for OpenTofu. A folder with `.tofu` or `.tofu.json` files is planned with OpenTofu without any flag, as Terraform does not read those files; otherwise OpenTofu is used if Terraform is not installed.

```sh
gocasso draw --source ./infra --engine tofu
```

![The web shop of example 02, planned by OpenTofu](../../img/examples/02.png)

The picture above was planned by Terraform; [example 14](../../examples/14-opentofu.md) draws the same code with OpenTofu and gets the same graph.

## The options

- `--engine tofu` asks for OpenTofu; `GOCASSO_ENGINE=tofu` does so for all runs. [Which engine is used](./variables.md#the-engine) has the rule.
- `gocasso doctor --engine tofu` says whether it is there:

```sh
gocasso doctor --engine tofu
```

- The other options for planning are those of [a Terraform folder](./variables.md).

## What can go wrong

- With **plan files** from OpenTofu, links that run through variables, locals and outputs are missing. Let gocasso run `tofu` itself where you can.
- `--mockcreds` does not look into `.tofu` files: a provider block there that has an `alias` or assumes a role needs a `.tf` file.

## Next

- [Plan files](./plan-file.md)
- [Variables, workspaces and engine](./variables.md)
