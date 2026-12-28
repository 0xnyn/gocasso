---
title: "Coming from TerraVision"
sidebarTitle: "From TerraVision"
description: "Move your commands and files over, and see what differs."
---

Use this if you know TerraVision.

gocasso is a Go port of TerraVision 0.60; see the [credits](https://github.com/0xnyn/gocasso/blob/main/CREDITS.md). Here you draw one of your diagrams with both, see what differs, and change your scripts.

## 1. The same graph first

In the folder of your code, or with a graph file of yours:

[//]: # (skip: it is about your own code)

```sh
terravision graphdata --source ./infra --outfile old.tvg.json
gocasso graph --source ./infra --compat terravision --outfile new.tvg.json
diff old.tvg.json new.tvg.json
```

`--compat terravision` makes TerraVision's graph, mistakes included. It is the same to the byte in [41 of 41 recorded projects](https://github.com/0xnyn/gocasso/blob/main/project/parity.md). Yours can still differ, since gocasso plans in its own way: in a copy, and without your local state.

## 2. Then the default

Leave out `--compat`, and gocasso corrects what TerraVision is known to get wrong. In the gocasso repository, for [one of the examples](https://github.com/0xnyn/gocasso/tree/main/examples/10-corrections-and-compat):

```sh
infra=examples/05-plan-file-ci/infra
files="--source $infra --planfile $infra/plan.json --graphfile $infra/graph.dot"
gocasso graph $files --compat terravision --outfile like-terravision.tvg.json
gocasso graph $files --outfile corrected.tvg.json
diff like-terravision.tvg.json corrected.tvg.json || true
```

Most of what you see are arrows that went both ways and now go one way. `gocasso corrections` lists every correction, and `--correction KW-01=off` switches one off.

## 3. Change the commands

| TerraVision | gocasso |
|---|---|
| `terravision draw` | `gocasso draw` |
| `terravision visualise` | `gocasso html`; `visualise` works too |
| `terravision graphdata` | `gocasso graph`; `graphdata` works too |
| `terravision mcp` | `gocasso mcp` |
| | `gocasso explain`, `validate`, `corrections`, `doctor`: new |

These flags are the same: `--source`, `--workspace`, `--varfile`, `--outfile`, `--format`, `--show`, `--simplified`, `--annotate`, `--ai-annotate`, `--planfile`, `--graphfile`, `--upgrade`, `--mockcreds`, `--engine`, `--use-tf-names`, `--use-resource-names`, `--fontsize`, `--iconsize`, `--title`, `--debug`, `--state`, `--security`, `--transport`, `--output-dir`.

New for several Terragrunt units: `--stack`, `--stack-plans`, `--stack-map`, `--group-by` and `--parallel`. A folder of units is linked by what the code says and not by guessing, so expect other arrows there; see [Several root modules in one diagram](../inputs/stacks.md).

Flags with underscores work: `--show_services` is `--show-services`. So the old spelling runs as it is:

```sh
gocasso graphdata --source examples/01-quickstart-graph-file/photos.tvg.json --show_services
gocasso visualise --source examples/01-quickstart-graph-file/photos.tvg.json --outfile photos
```

New ones include `--compat`, `--correction`, `--detail`, `--layout`, `--scale`, `--update`, `--changes`, `--drift`, `--cost`, `--findings`, `--timeout` and `--in-place`.

`TERRAVISION_ENGINE` and the variables that start with `TV_` count if [gocasso's own](../../reference/environment.md) are not set.

## 4. What stays

- **`terravision.yml`** beside your code is found by the same name. A `gocasso.yml` there counts as well, is joined with it, and wins where they differ. TerraVision does not know that name.
- **`.tvg.json`** graph files and **`tfdata.json`** from `--debug` can be read by either program. The graph format is TerraVision's Graph Format 1.0, unchanged, and `gocasso graph` writes it.
- **Suggestions by an AI** in `terravision.ai.yml` are read; new ones are saved as `gocasso.ai.yml`.
- **MCP tools** have the same names and parameters.

## 5. What is different

| | TerraVision | gocasso |
|---|---|---|
| To install | Python, Graphviz | One program; no release yet |
| Your folder during a plan | Files are written into it | Untouched; a private copy is used |
| Existing local state | Used | Ignored: all is planned as new |
| Arrangement | By Graphviz | gocasso's own, also with `--compat` |
| `*` in annotations | Matches the start of a name, so `*.logs` matches everything | [Any text](../shape/annotations.md#patterns); `*` alone is refused |
| `--annotate` with a `terravision.yml` | Replaces it | Added to it |
| draw.io | An export | Boxes nest, and [edits are kept](../../tutorials/editing-in-drawio.md) |
| The interactive page | Has secrets in clear | Hides those that it recognises |

An annotation file that relied on the old patterns can match less now. Check it with `gocasso validate`, and look at the result.

## 6. What is not there

- The formats of Graphviz itself, such as `dot` and `gv`, and `psd`, `eps` and `ps`. Take `pdf` or `svg`; [the list](#output-formats-that-are-not-there) says what for which.
- The hidden flag `--avl_classes`.
- Released packages, images and actions. You [build gocasso](../start/install.md).

[DEVIATIONS.md](https://github.com/0xnyn/gocasso/blob/main/DEVIATIONS.md) lists every known difference.

## The two profiles

| Profile | Corrections |
|---|---|
| `terravision` | None. The graph is TerraVision's, byte for byte |
| `default` | All |

`gocasso` uses `default`, which differs only where TerraVision says something false, such as two arrows for one dependency. `--compat terravision` chooses the other, and `--correction KW-10=off` switches a single one; `gocasso corrections` lists them. `--debug` says which made a difference for a source, and `gocasso explain` which of them one resource or link depends on. See [What gocasso corrects by default](../shape/corrections.md).

## What the profile changes in the drawing

`--compat terravision` is about the drawing too, also of a graph file:

| | By default | `--compat terravision` |
|---|---|---|
| Labels that are too long | Shortened so that they stay different, on up to three lines | Cut at the end, on two lines |
| Different resources with the same label | What tells them apart follows in brackets, such as the module: "ACM Certificate (acm_alb)" | The same label twice |
| Containers with nothing in them | An empty frame, except security groups that protect nothing in Terraform code | Left out, with a warning |
| An arrow from a shared service, such as a certificate, to a type that always has its arrows, such as a load balancer | Drawn | Left out |

Positions, sizes and the look are gocasso's either way; [The rendering notes](https://github.com/0xnyn/gocasso/blob/main/project/internals/rendering.md#changed-on-purpose) list what else differs. `--correction` does not change the drawing rules.

KW-74 is about several Terragrunt units. By default the links between them follow the inputs and outputs; with `--compat terravision` or `--correction KW-74=off` they are guessed from names, as TerraVision does. With `--stack`, `--stack-plans`, `--stack-map` or `--group-by` they are never guessed.

With `--compat terravision`, or `--correction KW-74=off`, it is done as in TerraVision: the plans are merged into one, in the order of the paths, with the resources of `live/app` in `module.live_app`. The first unit that fails ends the run. Links between units are guessed: for an input that takes `dependency.x.outputs.vpc_id`, every resource of the unit is linked to the first resource of `x` with `vpc` in its type, or else to the first of all. A unit with others below it is left out. A replay of the debug dump has no such links; by default it has them.

## Files that behave differently

| What | Now | In TerraVision |
|---|---|---|
| Graph file with errors that `validate` finds, such as a bad address (KW-48) | Refused, with the same messages. `--correction KW-48=off` draws it anyway | Drawn |
| Graph file with a target listed twice | Drawn once, with a warning, in `validate` too: TerraVision's own exports have some | Drawn; its validator refuses it |
| `$schema` in a graph file, or an envelope `{"$schema": "...", "version": "1", "graph": {...}}` (KW-47) | Read, in every profile. Another version is refused | One node for each character |
| Advice on how a graph draws | Only from `validate` | Only from its validator |
| Debug dump (KW-78) | Without secrets, in every profile, unless `--debug-unredacted` asks for them | All in clear |
| A key that is there twice in a graph file | Refused, in `validate` too. With KW-48 off, the last one is drawn, with a warning | The last one is drawn, without a word |
| A Git repository on any host (KW-211) | Cloned | Looked up in the public registry, unless the host has one of five endings |
| `.tf.json` and `.tofu` files, `override.tf` (KW-190) | Read, and overrides override | Left out, or read as ordinary files |
| `--varfile` and `terraform.tfvars` (KW-69) | `--varfile` wins, as in Terraform | `terraform.tfvars` wins |
| Names in `graph --show-services` (KW-206) | Those of the exported graph, `tv_aws_fargate` | Internal ones, `aws_fargate` |

## Output formats that are not there

The reference passes the name to Graphviz, so what works depends on its build.

| Reference | Use instead |
|---|---|
| `psd` | `png` or `svg` |
| `eps`, `ps`, `ps2` | `pdf` |
| `svg_inline` | `svg` |
| `dot`, `gv`, `xdot*`, `plain*`, `imap`, `json`, `json0`, `dot_json`, `xdot_json` | Nothing: they are Graphviz's own data. For the graph, use `gocasso graph` |

## In short

gocasso is a port of TerraVision, in Go, by the same rules. It is one program without Python and Graphviz, corrects known mistakes, arranges diagrams itself, keeps edits in draw.io files, and shows changes, drift and costs.
