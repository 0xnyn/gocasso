---
title: "Environment variables and limits"
description: "Every variable that gocasso reads, and the limits on its input."
---

A flag wins over a variable, and `gocasso doctor` shows which are set. A name in the second column counts if the `GOCASSO_` one is not set.

| Variable | TerraVision's name | Meaning |
|---|---|---|
| `GOCASSO_ENGINE` | `TERRAVISION_ENGINE` | As `--engine` |
| `GOCASSO_TIMEOUT_MINUTES` | `TV_TIMEOUT_MINUTES` | As `--timeout`, in minutes; 20 if not set, 0 for no limit |
| `GOCASSO_MAX_NODES` | `TV_MAX_NODES` | Most nodes in a graph, from any source; 10000 if not set |
| `GOCASSO_MAX_EDGES` | `TV_MAX_EDGES` | Most links; 100000 if not set |
| `GOCASSO_MAX_DEPTH` | `TV_MAX_DEPTH` | Most containers inside each other; 100 if not set |
| `GOCASSO_MAX_ADDRESS` | `TV_MAX_ADDRESS` | Longest address of a node, in bytes; 2048 if not set |
| `GOCASSO_MAX_INPUT_MB` | `TV_MAX_INPUT_MB` | Largest graph, plan, `terraform graph` or `tfdata.json` file, in MB; 256 if not set |
| `GOCASSO_COMPAT` | | As `--compat`: `terravision` or `default` |
| `GOCASSO_REDACT` | | As `--redact`: `standard` or `strict`; see [Secrets and redaction](../guide/overlays/secrets.md) |
| `GOCASSO_CORRECTIONS` | | As `--correction`, separated by commas: `KW-03=off,KW-05=off` |
| `GOCASSO_AGENTCORE` | `TV_AGENTCORE` | Path of an `agentcore.json`, or `off` |
| `GOCASSO_OLLAMA_*`, `GOCASSO_RESTAPI_*`, `GOCASSO_BEDROCK_*`, `GOCASSO_AI_*` | `TV_*` | See [AI suggestions](../workflows/ai/suggestions.md#backends-and-settings) |
| `SOURCE_DATE_EPOCH` | | Time for the footer, in seconds since 1970 |

## Limits

The limits hold for graph files, plans, recorded runs, `validate` and the MCP server, so that no input can use up the memory. Each must be a number from 0 up; 0 is no limit.

Terraform gets your whole environment, so `TF_VAR_*`, `TF_CLI_ARGS_*`, `TF_TOKEN_*` and cloud credentials work as usual.

The time limit counts for all commands of the engine together, then for the enrichment steps together, and then for the drawing. On the time limit or a cancellation the engine is interrupted, and two seconds later it is killed with all its providers.

## Other variables that gocasso reads

| Variable | Used for |
|---|---|
| `TF_TOKEN_<host>` | Login to a private registry of modules |
| `TF_PLUGIN_CACHE_DIR` | Where providers are cached; a stack shares one for the run if it is not set |
| `TG_TF_PATH`, `TERRAGRUNT_TFPATH` | The engine of your choice for Terragrunt; if neither is set, gocasso gives Terragrunt its own |
| `OLLAMA_HOST` | Address of Ollama if `GOCASSO_OLLAMA_HOST` is not set |
| `AWS_*`, `GOOGLE_*`, `ARM_*`, `AZURE_*`, `CLOUDSDK_CONFIG` | Cloud logins. Terraform uses them; `gocasso doctor` says whether one seems to be set up |
| `PATH` | Where the engines and other programs are found |
| `HOME`, `XDG_CACHE_HOME`, `USERPROFILE`, `LOCALAPPDATA`, `LocalAppData`, `WINDIR`, `PATHEXT` | The system's own: where the home, cache and font folders and the programs are |
| `WSL_DISTRO_NAME` | Set by WSL: files are then opened with `wslview` |

## Next

- [Configuration file](./configuration.md)
- [Exit codes](./exit-codes.md)
