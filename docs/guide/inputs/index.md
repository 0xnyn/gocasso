---
title: "Which input do I have?"
description: "Pick the page for what you want to draw."
---

gocasso draws from several kinds of source. `draw`, `html`, `graph` and `explain` read the same ones, so what you learn here holds for all four.

<CardGroup cols={2}>
  <Card title="I have a Terraform folder" href="/guide/inputs/terraform-folder">
    gocasso plans it in a private copy
  </Card>
  <Card title="I use OpenTofu" href="/guide/inputs/opentofu">
    Planned with tofu
  </Card>
  <Card title="I use Terragrunt" href="/guide/inputs/terragrunt">
    Each unit is planned through Terragrunt
  </Card>
  <Card title="I have a Git URL" href="/guide/inputs/git">
    Cloned and planned, any host
  </Card>
  <Card title="I have a plan file" href="/guide/inputs/plan-file">
    No engine and no credentials
  </Card>
  <Card title="I want to write it by hand" href="/guide/inputs/graph-file">
    A few lines of JSON
  </Card>
  <Card title="I have several root modules" href="/guide/inputs/stacks">
    One diagram of all of them
  </Card>
  <Card title="I have no credentials" href="/guide/inputs/mockcreds">
    Plan with placeholder credentials
  </Card>
  <Card title="Variables, workspaces, engine" href="/guide/inputs/variables">
    Options for planning
  </Card>
</CardGroup>

## Sources

`draw`, `html`, `graph` and `explain` read the same sources. `--source` is the current folder if it is not given.

| `--source` | What happens |
|---|---|
| A folder with Terraform code | `terraform` or `tofu` plans it, in a private copy |
| A folder with `terragrunt.hcl`, in it or below it | Terragrunt plans each unit. Several are drawn as one diagram, see [Several root modules](./stacks.md) |
| A Git URL, such as `https://github.com/org/repo//folder?ref=v1.2` | It is cloned and planned. Without `//folder`, the top folder. The host does not matter; see [Git repositories](./git.md#addresses) |
| A graph file, `.tvg.json` | It is drawn as written |
| A `tfdata.json` that `--debug` wrote | The recorded run is repeated, without an engine |
| A folder, with `--planfile` and `--graphfile` | The plan is read from the files, without an engine |

Only the first three run another program. A plan runs the providers and `external` programs that the code names, with your credentials: for code that you do not trust, use plan files.

## How the kind is told

What decides the kind of input: several root modules if one of the options for them is given, then plan files, then a name that ends in `.json`, then a `terragrunt.hcl` anywhere in the folder, else Terraform.
