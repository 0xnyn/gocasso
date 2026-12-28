---
title: "Comment the diagram on a pull request"
sidebarTitle: "Comment on a pull request"
description: "Show before, after and what the plan changes, in one comment."
---

Use this so that a reviewer sees the change to the architecture without reading the plan. The [diagram action](./github-actions.md) writes the comment; the other recipes have no comment step.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

## The smallest comment

Give the job the two permissions and the action its source. This is the plan-free form; the whole workflow is on the [GitHub Actions](./github-actions.md#the-smallest-workflow) page.

[//]: # (from: integrations/github-action/examples/pull-request.yml)

```yaml
permissions:
  contents: write # commits the pictures to the branch gocasso-diagrams
  pull-requests: write # comments
```

The comment has a picture of before and one of after. A later run updates the same comment: it is found by a hidden mark with the `artifact-name`, so give two diagrams of one pull request two names. If both pictures are the same there is no comment, or the existing one says that the pull request does not change the diagram.

The base is what the pull request is merged into, so changes that others merged in the meantime do not show as yours.

## Show what the plan changes

`--changes` puts a mark on each resource that the plan touches, and a legend below the diagram:

| Mark | The plan |
|---|---|
| `+` | creates it |
| `~` | updates it in place; also several resources in one icon that change differently |
| `±` | replaces it |
| `-` | deletes it |

![Planned changes as marks, with the legend](../../img/marks-changes.png)

The plan has to know your state, so make it where your credentials are. What gocasso plans itself, also with `--mockcreds`, has no state, and everything is "create". Try it on the made-up plan of example 08, from the top folder of the repository:

```sh
example=examples/08-interactive-html-overlays
gocasso draw --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --changes --outfile pull-request.svg
```

[//]: # (output)

```text
...
Note: the plan: 1 to create, 1 to update, 1 to replace, 2 to delete, 7 unchanged
Note: changes to resources that are not in the diagram: aws_s3_bucket.archive (delete)
Wrote pull-request.svg
```

A resource that is deleted and whose block is gone from the code has no place in the picture. Read the notes in the log.

In the action, pass the flag as an extra argument of the [plan-file workflow](./github-actions.md#from-a-plan-file). With `compare: "false"` the comment has one picture, the marked one, and the base plan files are not needed. These are the inputs of that workflow's action step with those two lines added:

[//]: # (from: integrations/github-action/examples/plan-file.yml, with two inputs of action.yml)

```yaml
      - uses: 0xnyn/gocasso/integrations/github-action@main
        with:
          version: 0.1.0-alpha.1
          source: infra
          planfile: plans/plan-head/plan.json
          graphfile: plans/plan-head/graph.dot
          compare: "false"
          extra-args: |
            --changes
```

See [Plan changes](../../guide/overlays/plan-changes.md) and [Marks and the legend](../../guide/overlays/marks.md).

## Where the pictures are

GitHub cannot show a file from an artifact in a comment. The action has two ways:

| | `images: branch`, the default | `images: link` |
|---|---|---|
| The comment | Shows the pictures | Links to the artifact |
| Needs | `contents: write` | `contents: read` |
| Cost | A branch that grows by two pictures for each change | None |
| Lasts | Until the branch is deleted | As long as the artifact, 90 days by default |

The branch, `gocasso-diagrams` unless `images-branch` says otherwise, shares no history with your code, and comments link to one commit of it, so older comments keep their pictures. In a private repository only people with access see them. If you delete the branch, the pictures of old comments disappear. If the commit to it is refused, for instance by a ruleset, the comment falls back to a link.

The comment text is also written to the summary of the job.

## Forks and permissions

The token of a pull request from a fork may only read. There is no comment and no commit; the diagram is in the artifact. Do not switch to `pull_request_target`: a plan runs providers and `external` programs from the pull request, there with a token that may write. The plan-file workflow needs a cloud login in its first job, which a fork usually does not get.

## Secrets

- **`plan.json` holds passwords in clear**, also those that Terraform marks as sensitive. The action uploads diagrams, never plans; your plan job should keep its artifact for a day.
- Pictures have names, labels, address ranges and arrows. In a public repository they are public.
- The `html` format shows attributes of resources. Secrets are hidden [as far as they can be recognised](../../guide/overlays/secrets.md), so look at a page before you publish it, or make it with `--redact strict`, and never pass `--show-sensitive` here.

## Next

- [Tutorial: from Terraform to a comment](../../tutorials/from-terraform-to-pr-comment.md)
- [Keep a diagram in the repository](./keep-current.md)
