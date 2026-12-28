---
title: "Several root modules in one diagram"
sidebarTitle: "Several root modules"
description: "Draw Terragrunt units, or root modules that read each other's state, as one architecture."
---

An architecture is often spread over many Terraform root modules, each with its own state: the units of a Terragrunt repository, or modules that read each other's outputs with `terraform_remote_state`. gocasso can draw them as one diagram. An instance that one unit creates is then drawn inside the subnet that another creates.

```sh
gocasso draw --source ./live                                          # plans the units of a folder
gocasso draw --source ./live --stack-plans ./plans                    # reads plans that you have made; runs no other program
gocasso draw --source ./live --stack-plans ./plans --group-by unit    # a box for each unit
gocasso draw --stack stack.yml --stack-map states.yml                 # root modules without Terragrunt, listed in a file
```

![The five units as one architecture](../../img/examples/16.png)

`html`, `graph` and `explain` take the same flags, and the [MCP server](../../workflows/ai/mcp-server.md) has them as `stack`, `stack_plans`, `stack_map` and `group_by`. [Example 16](../../examples/16-multi-unit-stack.md) can be run without Terraform or an account.

## The options

| Flag | Meaning |
|---|---|
| `--stack` | In place of `--source`: a folder of Terragrunt units, or a manifest that lists root modules with their plans |
| `--stack-plans` | A folder with a plan for each unit, as `terragrunt run --all --json-out-dir` writes it. If the plans are beside each `terragrunt.hcl`, the folder of the units itself |
| `--stack-map` | A file with links that the code does not say, such as whose state a `terraform_remote_state` reads |
| `--parallel` | How many units to plan at once, 1 if not given |
| `--group-by unit` | A box for each unit, and dashed lines for what they need of each other |

A unit that cannot be planned is a dashed red box with the reason in its tooltip, and there is a warning. There is also one for links that are only known from unit to unit. [Example 16](../../examples/16-multi-unit-stack.md) shows both.

## Where links come from

A link between two units is a chain of three steps, and each is written down somewhere:

| Step | Read from |
|---|---|
| Which resources use the variable `subnet_id`? | The configuration in the plan of the unit |
| What feeds that variable? | `terragrunt.hcl`, a `terraform_remote_state` data source, or your mapping file |
| What is the output `public_subnet_id` made of? | The configuration in the plan of the other unit |

Nothing is guessed from names. If a step cannot be followed, the link is drawn less precisely:

| Precision | When |
|---|---|
| Resource to resource | All steps are known. It is a link like any other, and puts resources into networks |
| Resource to unit | The output is known but comes from no resource, or the other unit has no plan |
| Unit to unit | Only the dependency is declared |

## With plans that you have

This runs no program, needs no credentials, and is the way to draw what is deployed. Let Terragrunt write the plans, with your own credentials:

```sh
terragrunt run --all --json-out-dir /tmp/plans plan   # /tmp/plans/<unit>/tfplan.json
gocasso draw --source live --stack-plans /tmp/plans
```

If the plans are beside each `terragrunt.hcl`, give the folder with the units for both. A plan is called `tfplan.json` or `plan.json`, or is the only file whose name ends in `plan.json`. A `graph.dot` from `terraform graph` is used if it is beside the plan; without one the graph is made from the plan.

Plans hold values in clear, passwords included. Do not commit them.

Plans of a deployed stack have the real IDs. Plans made before anything is deployed have the values of `mock_outputs`; these are recognised, and treated as not known yet.

## Letting gocasso plan the units

Without `--stack-plans`, gocasso runs Terragrunt itself, in a copy of the folder:

- Terragrunt is asked for the units' dependencies (`terragrunt find --json --dependencies`, as Terragrunt 1.2.4 has it). If it does not have the command, they come from the files.
- Units are planned in the order of their dependencies, one at a time unless you allow more with `--parallel`. Each of the others has a copy of its own, and downloads its own providers unless `TF_PLUGIN_CACHE_DIR` is set.
- No unit reaches its real backend, so everything is planned as new.
- **A dependency needs `mock_outputs`.** If a unit fails for lack of them, the message names the block, the file and the outputs to add.
- A unit that fails is shown as a placeholder with the reason. The others are drawn.

## What is understood in `terragrunt.hcl`

| Form | |
|---|---|
| `x = dependency.vpc.outputs.id`, also with `["key"]`, `[0]`, hyphens | Yes |
| Several references in one text, list, object or function call | Yes, each |
| `inputs = merge(local.common, { ... })` | Yes; later arguments win |
| `for` expressions, conditions, `try`, `lookup`, `concat` and the like | Yes |
| `inputs = dependency.vpc.outputs` | Yes, for outputs that exist |
| Locals of the same file | Yes. Terragrunt itself does not allow a dependency in them |
| Included files, with `shallow`, `deep` and `no_merge` | If the path is text, or uses only `find_in_parent_folders`, `get_terragrunt_dir` and `path_relative_to_include` |
| `dependencies { paths = [...] }` | Yes, as an order between units |
| An output whose name is computed | Resource to unit |
| `read_terragrunt_config(...).inputs` and other functions that load files | No; unit to unit |
| `terragrunt.stack.hcl` | No |

If the code of a unit is on disk, it is read too. The plan alone does not have locals or dynamic blocks, and does not say which attribute of an object is meant, so without code some links are missing and some go to all resources in an object.

## Root modules without Terragrunt

List them in a YAML file and name it with `--stack`. The list can also be the section `stack` of a `gocasso.yml`, whose other sections are then the annotations. Paths start from the file.

```yaml
units:
  - id: network
    plan: network/plan.json     # terraform show -json
    graph: network/graph.dot    # terraform graph; optional
    source: network             # the code; optional
  - id: app
    plan: app/plan.json
    source: app
    depends_on: [network]       # optional

remote_state:
  - data: network               # data.terraform_remote_state.network
    from: network               # is the state of this unit
    unit: app                   # only in this unit; optional

wires:
  - to: app.subnet_id           # variable subnet_id of app
    from: network.subnet_ids[0] # an output of network
```

An unknown key or unit is an error. No program runs: each unit needs its plan. `remote_state` can be left out if the backend settles it: all settings that name the state, such as `bucket` and `key`, are plain text in the data source and in the backend block of exactly one unit.

If it can neither be found out nor is listed, a warning names the data source.

`--stack-map` takes the same file without `units`. It adds wires to a folder of Terragrunt units or to a manifest. What you list wins over what is found.

## How units are drawn

**By default the network decides**, as in any diagram. An instance is in its subnet, whichever unit has the subnet. The unit of a resource is in the details of the HTML page and in a tooltip in draw.io.

**With `--group-by unit` each unit is a box.** A box can only be inside one other, so a network holds only what belongs to its own unit, and the networks that a unit makes itself stay in its box. A load balancer or database that has a copy in each of several subnets of another unit is drawn once here: the reason for the copies is in the other box.

Not all that is known can be a line between two resources. It is never drawn as one:

| | By default | `--group-by unit` |
|---|---|---|
| Resource to unit, unit to unit | Listed in the legend, under "Unit dependencies without a line" | A thick dashed line from box to box, to the unit that is needed. The legend calls it "Declared dependency" |
| A resource that is in the network of another unit | In it | In the box of its own unit. If no other line joins the two units, there is a dashed one |
| A unit that failed, or has no plan | An empty box with a dashed red frame, "database (not drawn)", with the reason as its tooltip | The same, with its lines |
| A unit of which nothing is drawn, such as one with only a security group | - | An empty box with a dashed grey frame, "security (nothing drawn)" |

In both cases there are warnings on standard error, with the whole reason. A graph file (`gocasso graph`) has only the links between resources and the boxes, not what the legend says.

Resources keep their Terraform addresses. Only if two units have a resource with the same address, both units get a prefix that looks like a module: `module.live-a.aws_vpc.main`.

## What can go wrong

- Units without any AWS, Azure or Google resource are placeholders, and so are those whose plan creates nothing.
- The whole diagram has the rules of one cloud provider, that of most resource blocks.
- Without an index in the code, a link between units is to all instances of a resource. Which of several subnets an instance is in is then not known, even if the plan has the real IDs.
- If two units with the same addresses are in one stack, rules that do not look into modules do not apply to them.
- A rule that goes by plain names, such as that of a DB subnet group, can match a resource of another unit. If the two units have nothing to do with each other the link is removed, with a warning. If they are connected it stays.
- Annotations in the units are merged. A `gocasso.yml` in the folder of the stack wins over them, and `--annotate` over that. A name in them must be the one in the merged diagram.
- `terraform_remote_state` data sources are not drawn: they are how units are joined, not a part of the system.
- `--varfile` and `TF_VAR_*` count for all units.
- `explain` starts from the merged graph, with the first five steps done. It says for a link between units which files join them, but not which corrections matter.
- The `tfdata.json` of `--debug` can be drawn again and gives the same graph, without what the legend says and without `--group-by`. Some steps cannot be repeated for several units, so it may lack links.

## Next

- [The stack manifest format](../../reference/stack-manifest.md)
- [Terragrunt](./terragrunt.md)
- [Example 16](../../examples/16-multi-unit-stack.md)
