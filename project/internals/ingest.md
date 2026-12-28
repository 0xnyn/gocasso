# Planning Terraform code: internals

The user side is in [the inputs pages](../../docs/guide/inputs/terraform-folder.md). This is how it is built, and how it differs from TerraVision 0.60.

This page says how gocasso gets from a folder of Terraform code to the graph that enrichment starts from, and where that differs from TerraVision 0.60. How the source itself is read is in [Reading Terraform source](../../docs/guide/inputs/terraform-folder.md).

| Package | Task |
|---|---|
| `internal/ingest/tfexec` | Finds the engine, makes a private copy, runs the commands |
| `internal/ingest/terragrunt` | The same for Terragrunt units |
| `internal/ingest/plan` | Reads and checks plan JSON |
| `internal/ingest/dot` | Reads the output of `terraform graph` without Graphviz |
| `internal/build` | Makes the base graph, writes the debug dump |
| `internal/stack` | Joins several root modules, see [Several root modules in one diagram](../../docs/guide/inputs/stacks.md) |

## The engine

### Why the graph is reduced

Terraform 1.7 and later print a graph between resources. OpenTofu and older versions only print the full one, with variables, locals, outputs and providers as nodes. TerraVision reads either as it is, and with the full one it loses each link that runs through anything but a resource.

gocasso asks every engine for the full graph and reduces it itself. The result is byte for byte what plain `terraform graph` prints, for every configuration in the tests, so both engines give the same diagram.

## Without cloud credentials

The azurerm provider asks for a token when it starts. For the time of the plan, gocasso answers that itself, as a managed identity would: a server on 127.0.0.1, at a random port and path, whose token no service accepts. It ends with the plan, or when that is cancelled. Settings for a real login in the provider block, the variables `ARM_*` and `AZURE_*`, and the login of the Azure CLI are not used.

## Plan files

## Terragrunt

Several units are drawn as a [stack](../../docs/guide/inputs/stacks.md): each is planned by itself, in the order of their dependencies, and resources are linked by what goes from the outputs of one unit into the inputs of another. They keep their addresses. A unit that fails is a placeholder.

The engine runs in the folder that Terragrunt makes in its cache. For a source such as `../..//modules/app` that is the subfolder, `modules/app` in the copy of what is before the double slash. gocasso finds it by the list of copied files, `.terragrunt-module-manifest`, that Terragrunt leaves there, and writes the local backend and the placeholder credentials into it.

## The base graph

Each planned instance is a node with the attributes of the plan. `aws_subnet.a[0]` is called `aws_subnet.a[0]~1`; `for_each` keys stay as they are. A value that is only known after apply is `true`. The links come from Terraform's graph, and from address ranges of VPCs and subnets. The functions in `internal/build/build.go` list the quirks that are kept, marked "Upstream quirk".

## Debug dump

With `DebugDir`, `tfdata.json` is written there before enrichment, or, after an error, with what there is by then. The format is that of TerraVision's `--debug`, byte for byte, so either program can replay the dump of the other.

## Differences from TerraVision

| gocasso | TerraVision |
|---|---|
| Runs in a copy | Writes to the source folder, and rewrites files with a `cloud` block |
| Existing local state is ignored | Resources in it are not new |
| Reduced graph for all engines | Links are lost with OpenTofu and Terraform before 1.7 |
| No Graphviz needed to read the graph. DOT with `rank`, or drawing attributes, is refused | Uses `dot` |
| Placeholder credentials work with version 5 of the AWS provider: a `dynamic` block for nothing takes the user's roles away | It writes roles that are null. That version refuses the one with a web identity, and the plan fails |
| Placeholder credentials for Azure | None: Azure code needs a login |
| Placeholder credentials with Terragrunt too, also for a source with a `//subfolder` | `--mockcreds` is ignored |
| Our override file wins over all others | One that sorts later wins, and `init` contacts the real backend |
| Terragrunt: all dependencies get the override, each unit has its own data folder, relative `--varfile` paths work, the user's `TF_CLI_ARGS_init` is kept | Direct dependencies only, one folder for all, relative to the unit, replaced |
| A binary plan file gets a message with the command to convert it | A decoding error |
| `--graphfile` without `--planfile` is an error | It is ignored |
| A resource with `module.` in its key but outside of a module is in `main` | A crash |
| Time limit for the engine, too | For enrichment only |

## Not tested

Windows: the code compiles, but no part of it has run there. Creating the copy needs the right to make symbolic links; without it, switch on Developer Mode or use `--in-place`.

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

Reduced to the graph between resources, see below

#### Running in place

`InPlace` runs in the folder itself, for modules that are too large to copy. The override file and changes to the lock file are undone afterwards, or by the next run if this one is killed. Files that providers write during the plan stay. Two runs in one folder are refused. It is not available for Terragrunt.

`engine.Compile` calls them in this order. What decides

[Planning Terraform code](../../docs/guide/inputs/terraform-folder.md) has the details.

`MockCreds` plans AWS, Google Cloud and Azure code with placeholder credentials.

, as in TerraVision.

Secrets in it are hidden:

[Usage](../../docs/guide/start/how-it-works.md) lists the limits for links, nesting, addresses and files.

