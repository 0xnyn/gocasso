---
title: "Troubleshooting"
description: "Messages and symptoms, and what to do."
---

Look here when a command fails or a diagram looks wrong.

Start with `gocasso doctor`. It shows which Terraform or OpenTofu would be used, and what is missing.

To see what the engine itself says, add `--debug`. This also writes `tfdata.json`, with which the run can be repeated without an engine:

```sh
gocasso draw --source ./infra --debug
gocasso draw --source tfdata.json --format svg
```

Secrets in `tfdata.json` are hidden, as far as the plan marks them or their names give them away. Look into it before you attach it to an issue, or write it with `--redact strict`, which leaves only names and links. `--debug-unredacted` leaves them in clear.

## The environment: doctor

```sh
gocasso doctor
```

It shows the engine that would be used and why, whether a login for each cloud seems to be set up, optional programs, folders, what is in the program, such as its layout engines, and settings from the environment. Values that may be secret are not shown, and logins are not tried.

## Debug files

| Flag | Meaning |
|---|---|
| `--debug` | Show details and what the engine prints. For Terraform code and plan files, also write `tfdata.json` to the current folder, with secrets hidden. Only what the plan marks as sensitive or what has a telling name is known to be a secret, so look into it before you share it |
| `--debug-unredacted` | With `--debug`: leave everything in `tfdata.json` in clear, **passwords included** |

With `--debug`, `tfdata.json` is written before the graph is built, or, after an error, with what there is by then. It is only readable by its owner. See [secrets](../overlays/secrets.md#debug-files).

## Terraform

### 'terraform' not found in PATH

Install [Terraform](https://developer.hashicorp.com/terraform/install) or [OpenTofu](https://opentofu.org/docs/intro/install/). Or draw without either, from [plan files](../inputs/plan-file.md) or a graph file.

If it is installed, the program that starts gocasso may have another `PATH` than your terminal, as desktop apps do.

### version ... is not supported

The version must be 1.x. In practice it must be 1.4 or later: older ones fail at `workspace select`.

### Required variable(s) with no value

gocasso cannot ask for values. Give them with `--varfile prod.tfvars`, in a `terraform.tfvars` or `*.auto.tfvars` in the source folder, or as `TF_VAR_name` in the environment.

### No usable cloud credentials

The code is then planned with placeholder credentials, and a message says so. If the plan still fails, the message names data sources that look up existing resources: they need real credentials, for which read-only access is enough.

The providers `azuread` and `azapi` have no placeholders: they need `az login`.

Where you have no access, let somebody else, or a pipeline, make [plan files](../inputs/plan-file.md).

### If the source is a reusable module, draw a folder that uses it

A module by itself often lacks values or creates nothing. Draw a root module: an `examples/` or environment folder. In a Git repository, add it to the URL: `https://github.com/org/repo//examples/complete`.

### No Terraform .tf files found

`--source` must be the folder with the `.tf` files, not one above it, and not a file. A folder with only `.tf.json` or `.tofu` files counts too, except with `--compat terravision`; `.tofu` files need OpenTofu.

### Module or provider download fails

- Private registries: set `TF_TOKEN_<host>`, with `_` for each dot, such as `TF_TOKEN_app_terraform_io`.
- Private Git repositories: gocasso uses your `git` and its access. Check that `git clone` works. Any host will do; [A Git repository](../inputs/git.md#addresses) lists the forms of an address.
- An outdated cache: delete gocasso's cache folder, which `gocasso doctor` names. Add `--upgrade` for newer versions of modules and providers.

### My backend, state or Terraform Cloud

gocasso replaces the backend by an empty local one, in its private copy only. So it needs no access to your state, and every resource is planned as new: the diagram shows all of the code, not just what changes. Nothing in your folder is changed, and there is no `terravision_override.tf` to clean up.

### Too large to copy

At most 1 GiB is copied. Move large files that are not code out of the folder, or use `--in-place`. gocasso then plans in your folder and undoes its own changes afterwards.

### It takes too long

The limit is 20 minutes for the engine, again for building the graph, and again for drawing. Raise it with `--timeout 1h`; a number alone is minutes. Ctrl+C stops everything, Terraform's providers included, within a few seconds.

"Layout simplified to meet the time limit" means that the arrangement was cut short: some lines may run through boxes. Graphs in which nearly everything is linked to everything take longest. A longer `--timeout` or `--simplified` helps.

### ... over the limit of ...

So that no input can use up the memory, there are limits on nodes, links, containers inside each other, the length of an address and the size of a file. The message names the variable that raises the limit:

| Variable | Limit if not set |
|---|---|
| `GOCASSO_MAX_NODES` | 10000 |
| `GOCASSO_MAX_EDGES` | 100000 |
| `GOCASSO_MAX_DEPTH` | 100 |
| `GOCASSO_MAX_ADDRESS` | 2048 bytes |
| `GOCASSO_MAX_INPUT_MB` | 256 |

0 is no limit. A negative number is an error.

## Plan files

| Message | What to do |
|---|---|
| `File is not valid JSON. If this is a binary .tfplan file, convert it` | `terraform show -json tfplan.bin > plan.json` |
| `Not a Terraform plan JSON. Missing 'resource_changes' key` | Use `terraform show -json` on a saved plan, not `terraform plan -json` |
| `No resources found in plan` | The plan changes and creates nothing. Check variables and workspace |
| `--planfile requires --graphfile and --source` | Give all three, `--source .` too |
| `Cannot map node ... to graph connections` | The plan and the graph are of different code, or one is older. Make both again |

## The diagram

### There is nothing to draw

The code has no AWS, Azure or Google Cloud resources. Others are not drawn by themselves.

### Something is missing, or should not be there

```sh
gocasso explain aws_lb.main --source tfdata.json
```

This says which step added, merged or removed a resource or an arrow. Common reasons:

- `count = 0` or a condition with the variables that were used: check `--varfile` and `--workspace`.
- Several resources are drawn as one, such as a load balancer with its listeners and target groups.
- IAM and similar detail is not drawn, and `--simplified` leaves out more.

Add or remove things with an annotation file, `terravision.yml` or `gocasso.yml` in the source folder:

```yaml
format: 0.3
connect:
  aws_lambda_function.api:
    - aws_rds_cluster.db: Queries
remove:
  - aws_iam_role.*
```

`gocasso validate terravision.yml` finds mistakes in it.

### Too much to read

Try `--simplified`. `html` has search and zoom. `--layout dot` arranges things differently, if Graphviz is installed.

### A resource has no icon

A warning names the type. It is drawn with its name in an empty frame. Please report it.

### The file has another name than I asked for

Diagrams of Terraform code get the provider in their name: `--outfile shop` writes `shop-aws.png`. With an extension, `--outfile shop.png`, the name is used as it is.

### `--show` opens nothing

On WSL, install `wslu`, which has `wslview`. Elsewhere on Linux, `xdg-open` is needed. The file is written in any case.

For `.drawio` files without the desktop app, open [https://app.diagrams.net](https://app.diagrams.net) and use File > Open.

### Files that are skipped

A file that gocasso cannot parse is skipped with a warning. Its resources stay in the diagram, but links that only its expressions show are lost. Valid Terraform that is skipped:

- `[for x in y : 1]`: a `for` expression whose result is a bare number.
- Names with letters outside ASCII, and files that start with a byte order mark.

If a file cannot be read, lines that start with `&&` or `||` are joined to the line before and it is tried once more. A file that is not UTF-8 ends the run.

## AI suggestions

If the service cannot be reached, the diagram is drawn without suggestions and a warning says why. For Ollama:

```sh
ollama serve
ollama pull llama3
```

Use `--ollama-host` and `--ollama-model` for another server or model. `--ai-preview` shows what would be sent. More is in [AI suggestions](../../workflows/ai/suggestions.md).

## Still stuck?

Open an [issue](https://github.com/0xnyn/gocasso/issues) with the command, its output with `--debug`, and `gocasso doctor`. Remove account numbers, names and secrets first.
