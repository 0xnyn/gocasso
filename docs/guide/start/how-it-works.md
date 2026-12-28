---
title: "How it works"
description: "Source, graph, picture: what gocasso does between your code and the diagram."
---

Read this once to know what runs on your machine, and which step to look at when a diagram is not what you expected.

gocasso turns a **source** into a **graph**, and the graph into a **picture**:

1. A source is Terraform, OpenTofu or Terragrunt code, a Git repository, plan files, or a graph file. [Which input do I have?](../inputs/index.md)
2. The graph says which resource contains which and which points at which. `gocasso graph` [writes it as JSON](../output/graph-json.md), and `gocasso explain` [says where each part comes from](../shape/explain.md).
3. The picture is one arrangement of the graph, written in [every format you ask for](../output/pictures.md).

## The commands

| Command | Does |
|---|---|
| [`draw`](../output/pictures.md) | Draws a diagram |
| [`html`](../output/html.md) | Writes an interactive page |
| [`graph`](../output/graph-json.md#graph) | Writes the graph as JSON |
| [`explain`](../shape/explain.md) | Says why something is in the diagram, or not |
| [`corrections`](../shape/corrections.md) | Lists the corrections, which are on or off |
| [`validate`](../output/graph-json.md#validate) | Checks a graph file or an annotation file |
| [`doctor`](../help/troubleshooting.md#the-environment-doctor) | Shows which engine, tools and folders would be used |
| [`mcp`](../../workflows/ai/mcp-server.md) | Serves AI assistants |
| `icons licenses`, `version`, `completion` | Terms of the icons, the version, shell completion |

`gocasso --help` lists them and the exit codes, and `gocasso --version` (or `-v`) prints the version.

`gocasso <command> --help` lists all flags, and so does the [command line reference](../../reference/cli/gocasso.md). Flags may be written with underscores too.

## What runs when you draw Terraform code

| Command | Notes |
|---|---|
| `init -input=false -reconfigure` | Without `-reconfigure` if there is a `cloud` block. With `-upgrade` if asked |
| `workspace select -or-create=true <name>` | Terraform 1.4 or later |
| `plan -refresh=false -input=false -lock=false -out ...` | `--varfile` in the order given, relative to the current directory |
| `show -json` | |
| `graph -type=plan` | Reduced to the graph between resources |

### Your files are not changed

The engine runs in a copy, in the folder for temporary files:

- The root module and the local modules it calls are copied. Everything else around them is there as links, so `../` works.
- State files, `.terraform` and `.terragrunt-cache` are left out. Existing local state is therefore ignored, and everything is planned as new.
- An override file in the copy replaces any backend, and any `cloud` block, by an empty local one. Its name sorts after all other override files, because the last one wins.
- Paths of the copy in the plan and in messages are replaced by the real ones.
- If the module has no `.terraform.lock.hcl`, gocasso keeps the one that `init` made in its own cache, for the next run.
- At most 1 GiB is copied.

After a crash or a kill the source is as it was. The copy is removed at the start of the next run.

What a copy cannot prevent: a provider or an `external` program that writes to an absolute path, through a link to a folder within the module, or by `../` into a folder that is not a local module.

`--in-place` plans in your folder instead: see [running in place](../inputs/variables.md#running-in-place).

## Next

- [Draw a Terraform folder](../inputs/terraform-folder.md)
- [How much to show](../shape/detail.md)
