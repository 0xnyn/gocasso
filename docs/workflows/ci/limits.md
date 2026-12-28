---
title: "Exit codes, limits and timeouts in pipelines"
sidebarTitle: "Exit codes and limits"
description: "Which codes fail a job, how long gocasso may run, and what it may read."
---

Use this when a job fails, hangs or uses too much memory.

## Exit codes

| Code | Meaning | In a pipeline |
|---|---|---|
| 0 | Success, perhaps with warnings | Pass |
| 1 | The command failed, or `doctor` found a problem | Fail |
| 2 | The command line was wrong; nothing was done | Fail: fix the pipeline |
| 3 | `validate` found errors in the file, or it is not JSON or YAML | Fail: fix the file |
| 130 | Interrupted, such as by the job's own timeout or a cancellation | Usually not a failure of gocasso |

No code means "warning". Warnings go to the log and the code stays 0, also for resources that are drawn without attributes and for a layout that was cut short. Read them, or grep the log for `Warning:` if your team wants to fail on them.

[//]: # (exit: 3)

```sh
gocasso validate examples/01-quickstart-graph-file/broken.tvg.json
```

[//]: # (output)

```text
...
Error: examples/01-quickstart-graph-file/broken.tvg.json is not a valid graph: 2 errors
```

With `--ai-annotate`, a model that cannot be reached leaves the diagram without suggestions and a warning; `--ai-strict` makes the command fail instead. Do not send code to a model from CI unless you mean to: see [what is sent](../ai/suggestions.md#what-leaves-your-machine).

## Timeouts

`--timeout` (or `GOCASSO_TIMEOUT_MINUTES`) is 20 minutes unless set. The limit counts for planning, again for building the graph, and again for drawing, so set the timeout of the CI job longer than all three. When it is reached the engine is interrupted, two seconds later it is killed with its providers, and gocasso fails. `0` is no limit, which is rarely wanted in CI.

```sh
example=examples/05-plan-file-ci/infra
gocasso draw --source $example --planfile $example/plan.json --graphfile $example/graph.dot \
  --timeout 5m --outfile limits.svg
```

## Limits on the input

So that no input can use up the memory of a runner, gocasso refuses a graph that is too large and names the variable to raise:

| Variable | Limit if not set |
|---|---|
| `GOCASSO_MAX_NODES` | 10000 nodes |
| `GOCASSO_MAX_EDGES` | 100000 links |
| `GOCASSO_MAX_DEPTH` | 100 containers inside each other |
| `GOCASSO_MAX_ADDRESS` | 2048 bytes for an address |
| `GOCASSO_MAX_INPUT_MB` | 256 MB for a graph, plan, `terraform graph` or `tfdata.json` file |

[//]: # (exit: 1)

```sh
example=examples/05-plan-file-ci/infra
GOCASSO_MAX_NODES=2 gocasso draw --source $example --planfile $example/plan.json \
  --graphfile $example/graph.dot --outfile limits.svg
```

[//]: # (output)

```text
...
Error: examples/05-plan-file-ci/infra has 11 nodes, over the limit of 2; set GOCASSO_MAX_NODES to a larger number, or to 0 for no limit
```

`0` turns a limit off. See [all variables](../../reference/environment.md).

## Stacks and memory

With several root modules or Terragrunt units, `--parallel` plans more units at once, and each takes memory for its providers. It is 1 unless set; keep it there on a small runner. Without `TF_PLUGIN_CACHE_DIR` shared by them, each downloads its providers. Plans made already (`--stack-plans`) run nothing. See [several root modules](../../guide/inputs/stacks.md).

## What the log looks like

`draw` writes files. Its notes, warnings and errors go to standard error, and nothing goes to standard output. `graph` writes JSON to standard output and everything else to standard error, so it can be piped. The output is plain text: no colour and no progress bar, and no behaviour that depends on `CI` or `NO_COLOR`. `--debug` shows more, and for Terraform code and plan files also writes `tfdata.json`: do not upload it without looking.

## Caches

| What | Where | Keep it between runs |
|---|---|---|
| Downloaded modules and lock files of gocasso | `~/.cache/gocasso` on Linux (`XDG_CACHE_HOME` moves it), `~/Library/Caches/gocasso` on macOS, `%LocalAppData%\gocasso` on Windows | Yes, if `init` is slow |
| Terraform providers | `TF_PLUGIN_CACHE_DIR`, if you set it | Yes: the azurerm provider alone takes 220 to 430 MB |

`gocasso doctor` names the cache folder and says which variables are set:

```sh
gocasso doctor
```

It ends with 1 only if something is wrong. In a container job, `HOME` must be a folder the user can write.

## Next

- [Exit codes](../../reference/exit-codes.md)
- [Troubleshooting](../../guide/help/troubleshooting.md)
