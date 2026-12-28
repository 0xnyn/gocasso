---
title: "Variables, workspaces and engine"
description: "The options for planning: variables, workspaces, Terraform or OpenTofu, and time."
---

Use this when a plan needs values, another workspace, another engine or more time. These options are for code that gocasso plans.

```sh
gocasso draw --source ./infra --varfile prod.tfvars --workspace production
gocasso draw --source ./infra --engine tofu
gocasso draw --source ./infra --mockcreds
```

| Flag | Meaning |
|---|---|
| `--varfile` | Values for variables; repeat it for several files, the last wins |
| `--workspace` | Terraform workspace, `default` if not given |
| `--engine` | `terraform`, `tofu` or `auto`: OpenTofu for a folder with `.tofu` files, which Terraform cannot read; else Terraform if installed, else OpenTofu |
| `--upgrade` | `init -upgrade` |
| `--mockcreds` | Placeholder credentials for AWS, Google Cloud and Azure. Also tried when there are none. Data sources that look up existing resources cannot work that way, and neither can the providers `azuread` and `azapi`. [Details](./mockcreds.md) |
| `--in-place` | Plan in the folder itself, for code that is too large to copy |
| `--timeout` | Longest time for planning, again for building the graph, and again for drawing, such as `45m`, `90s` or `1h30m`. A number alone is minutes. 20 minutes if not given, `0` for no limit. If the layout takes longer, the picture is simpler, with a warning; a file that is not finished by then is an error. See [limits](../../reference/environment.md#limits) |

The flags for planning (`--varfile`, `--workspace`, `--engine`, `--upgrade`, `--mockcreds`, `--in-place`, `--parallel`) are an error with a `.json` source, `--stack-plans` or a manifest, where nothing is planned.

## The engine

Without `--engine`, `GOCASSO_ENGINE` counts, then `TERRAVISION_ENGINE`. With `auto`, a root module with `.tofu` or `.tofu.json` files that finds no OpenTofu is an error. The program must be in an absolute folder of the `PATH`, and its version must be 1.x.

The engine gets the user's environment, `TF_VAR_*` and `TF_CLI_ARGS_*` included. Only `TF_DATA_DIR`, `TF_INPUT`, `TF_IN_AUTOMATION` and `CHECKPOINT_DISABLE` are set, and `TF_WORKSPACE` and `TF_LOG*` removed (`TF_LOG*` stays with debug output). Its standard input is empty, so it cannot ask for anything. If variables have no value, the error lists them and how to supply them.

## Running in place

With `--in-place` the engine runs in the folder itself, for modules that are too large to copy. The override file and changes to the lock file are undone afterwards, or by the next run if this one is killed. Files that providers write during the plan stay. Two runs in one folder are refused. It is not available for Terragrunt.

## What can go wrong

- [Required variable(s) with no value](../help/troubleshooting.md#required-variables-with-no-value)
- [It takes too long](../help/troubleshooting.md#it-takes-too-long)

## Next

- [Without cloud credentials](./mockcreds.md)
- [A Terraform folder](./terraform-folder.md)
- [Environment variables](../../reference/environment.md)
