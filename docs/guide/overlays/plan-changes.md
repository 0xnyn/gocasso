---
title: "Plan changes"
description: "Show on the diagram what a plan creates, updates, replaces and deletes."
---

Use this to review a change. It is of use with a plan file made with your state: what gocasso plans itself does not know your state, so there everything is "create". In the top folder of the repository, with the made-up files of example 08:

```sh
example=examples/08-interactive-html-overlays
gocasso draw --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --changes --outfile changes.png
```

![Planned changes as marks](../../img/marks-changes.png)

## The marks

| Mark | Action |
|---|---|
| `+` | create |
| `~` | update; also a node whose resources do not all have the same action |
| `±` | replace, in either order |
| `-` | delete |
| `.` | forget: taken out of the state only |
| none | no change, or a data source that is read |

- Rows have the path of each part that differs, with the value before and after. Lists are compared item by item if they are as long as each other. What a created resource has is not repeated.
- Secrets are hidden on both sides, if either is marked. That they differ is still shown.
- A deleted resource has a node, but no attributes.
- A resource whose block is gone from the code is in the plan, but not in Terraform's graph. It is not drawn, and a note names it.
- A resource without a zone is drawn in a zone named `"UNKNOWN"`. A deleted subnet is one.

## Options

`--changes` marks each resource. `gocasso html --changes` has the values before and after in the tab **Changes**. `--marks changes` chooses these marks on a picture, see [marks](./marks.md).

## What can go wrong

- A resource that is deleted and no longer in the code has no place in the picture: read the notes that gocasso prints.

## Next

- [Review a change](../../tutorials/reviewing-changes.md), step by step, and [example 08](../../examples/08-interactive-html-overlays.md)
- [Show it on each pull request](../../workflows/ci/pull-request.md)
- [Drift](./drift.md), [costs](./costs.md), [security findings](./security.md) and [marks](./marks.md)
- [Comment on a pull request](../../tutorials/from-terraform-to-pr-comment.md)
