---
title: "The interactive HTML page"
description: "One HTML file with search, zoom and the attributes of each resource."
---

Use this to explore a diagram, to share it with details, or to show state, findings and costs.

```sh
gocasso html --source tfdata.json --show
```

The file has search, zoom and the attributes of each resource, and needs no network. `--no-timestamp` leaves the time of drawing out of it.

**Secrets are hidden** as far as they can be recognised, see [Secrets and redaction](../overlays/secrets.md). Look at a page before you publish it, or make it with `--redact strict`, which shows no texts but names and a few kinds of values. `--show-sensitive` turns all hiding off.

| Flag | Adds |
|---|---|
| `--state state.json` | Deployed values, from `terraform state pull` or `terraform show -json` |
| `--drift` | With `--state`: where the state differs from the plan |
| `--changes` | What the plan does with each resource |
| `--cost costs.json` | Monthly costs, from `infracost breakdown --format json` |
| `--security auto` | Findings of Checkov or Trivy, which it runs on the plan |
| `--findings results.sarif` | Findings from a file: SARIF, or the JSON of Checkov or Trivy |

What gocasso plans itself does not know your state, so with it `--changes` only says "create". Use it with plan files from a `terraform plan` that does.

![The interactive page draws changes on the diagram](../../img/examples/08.png)

## What is in the page

**Graph files** make a page too. A graph file has no attributes, so its page shows names and connections, and says in the details that there are no attributes. Search, zoom, connections, flows, `--state` and `--findings` are useful without them. `--security` still needs a plan.

The page is safe to open: text from the input reaches it only as text, and a Content-Security-Policy allows just its own style and scripts, and no network.

## What can go wrong

- `--security` needs a source with a plan.

## Next

- [Example 08](../../examples/08-interactive-html-overlays.md)

- [Plan changes](../overlays/plan-changes.md), [drift](../overlays/drift.md), [costs](../overlays/costs.md), [findings](../overlays/security.md)
- [Secrets and redaction](../overlays/secrets.md)
