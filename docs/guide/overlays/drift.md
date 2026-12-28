---
title: "Drift"
description: "Compare what is deployed with what the code asks for."
---

Use this to find what somebody changed by hand. Save the state with `terraform state pull > state.json`; gocasso does not fetch it.

```sh
example=examples/08-interactive-html-overlays
gocasso html --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --changes --state $example/state.json --drift \
  --outfile review.html
```

![A web page with changes, drift, costs and findings](../../img/examples/08.png)

## The options

`--state` adds the deployed values; `--drift` compares them with the plan, and needs `--state`. `draw` takes `--state` and `--drift` too, and `--marks drift` shows `≠` on what differs.

| Kind | Meaning |
|---|---|
| Differs | The state has another value than the plan is going to set. Values known only after apply are left out |
| Only in the state | Deployed, but the plan deletes it or does not have it |
| Only in the code | In the plan, but not in the state |

| Source | Notes |
|---|---|
| `terraform show -json`, state files of version 4 | Data sources and deposed instances are left out. Older versions and plans are refused |

Secrets are not in what gocasso reads from a state, so these are not compared. A resource that was moved is found under its earlier address.

## What can go wrong

A recorded `tfdata.json` can have `false` in place of values that were unknown inside a list. They show up as differences.

## Next

- [Plan changes](./plan-changes.md)
- [Secrets](./secrets.md)
- [Example 08](../../examples/08-interactive-html-overlays.md)
