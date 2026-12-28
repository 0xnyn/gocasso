---
title: "Without cloud credentials"
description: "Plan AWS, Google Cloud and Azure code with placeholder credentials."
---

Use this when you have the code but no access to the cloud.

```sh
gocasso draw --source ./infra --mockcreds
```

`--mockcreds` plans AWS, Google Cloud and Azure code with placeholder credentials. It is also tried by itself when a plan fails because there are none, or they are invalid or expired. Real credentials in the environment are then hidden, and a region is set if there is none.

Data sources that look up existing resources cannot work that way; the error names them. Provider blocks are looked for in `.tf` files only, so one in a `.tofu` or `.tf.json` file that has an `alias` or assumes a role keeps its own settings.

## Azure

The azurerm provider asks for a token when it starts. For the time of the plan, gocasso answers that itself, on 127.0.0.1, with a token that no service accepts. Settings for a real login in the provider block, the variables `ARM_*` and `AZURE_*`, and the login of the Azure CLI are not used.

| Limit | What you see |
|---|---|
| Data sources of azurerm send the placeholder token to Azure, which refuses it. Without a network the provider can go on trying until `--timeout` | A warning that names them before the plan, and an error after it. `azurerm_client_config` works |
| The providers `azuread` and `azapi` sign in themselves | An error that names the provider, with what to do. There is no automatic second try for such code |
| Version 2 of azurerm and older | An error |
| `enhanced_validation` in the `features` block of version 5 makes the provider call Azure | An error of the provider |

Tested with versions 3.117.1, 4.81.0 and 5.16.0 of azurerm and Terraform, on macOS.

## What can go wrong

- Data sources that look up existing resources need real credentials; read-only access is enough.
- The providers `azuread` and `azapi` sign in themselves: use `az login` or [plan files](./plan-file.md).

## Next

- [Plan files](./plan-file.md)
- [Troubleshooting](../help/troubleshooting.md)
