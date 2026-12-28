---
title: "Stack manifest format"
description: "The YAML file that lists root modules for --stack and --stack-map."
---

A manifest lists root modules for `--stack`, and `--stack-map` takes the same file without `units` to add links that the code does not say. The list can also be the section `stack` of a `gocasso.yml`. [Several root modules](../guide/inputs/stacks.md) shows it in use.

```yaml
units:
  - id: network
    plan: network/plan.json
```

| Key | In | Meaning |
|---|---|---|
| `units` | top | The root modules, a list |
| `id` | `units` | Name of the unit; required |
| `plan` | `units` | Output of `terraform show -json` |
| `graph` | `units` | Output of `terraform graph`; optional |
| `source` | `units` | The code; optional |
| `depends_on` | `units` | List of other units; optional |
| `remote_state` | top | Whose state a `terraform_remote_state` data source reads |
| `data` | `remote_state` | Name of the data source; required |
| `from` | `remote_state` | The unit whose state it is; required |
| `unit` | `remote_state` | Only in this unit; optional |
| `wires` | top | Links that you write yourself |
| `to` | `wires` | A variable of a unit, such as `app.subnet_id`; required |
| `from` | `wires` | An output of a unit, such as `network.subnet_ids[0]`; required |

Paths start from the folder of the file. Any other key, or an unknown unit, is an error.

## Next

- [Several root modules](../guide/inputs/stacks.md)
- [Example 16](https://github.com/0xnyn/gocasso/tree/main/examples/16-multi-unit-stack) has a manifest with remote state
