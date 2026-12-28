---
title: "Questions and answers"
sidebarTitle: "FAQ"
description: "Safety, the diagram and the program."
---

Short answers to the questions that come up first.

## Safety

### Does it change anything in my cloud?

No. gocasso runs `init` and `plan`, never `apply`. It replaces the backend by an empty local one in its private copy, so it does not touch your state either.

### Does it need cloud credentials?

| Source | Credentials |
|---|---|
| Graph file, plan files, `tfdata.json` | None |
| Code for AWS, Google Cloud and Azure | None, unless it looks up existing resources with data sources. `--mockcreds` plans with placeholders |
| Code that uses the providers `azuread` or `azapi` | A login. Or use [plan files](../../tutorials/from-terraform-to-pr-comment.md) |

Without `--mockcreds`, a plan uses the credentials that Terraform finds, as `terraform plan` would. Rights to read are enough.

### What leaves my machine?

gocasso itself sends nothing, with one exception that you have to ask for: `--ai-annotate` sends a prompt to the service that you name. [What is sent and what is not](../../workflows/ai/privacy.md) says what is in it, and `--ai-preview` shows it without sending.

Programs that gocasso starts do use the network: Terraform for providers and your cloud, Git for modules. With an [assistant](../../workflows/ai/assistants.md), the app sends its model what gocasso's tools return.

### Can I draw code that I do not trust?

Not by naming its folder: a plan runs the providers and programs that the code names, with your rights. Let it be planned in a place that has nothing to lose, and draw from the plan files. Drawing them runs nothing.

### Are there secrets in the output?

Pictures have names, labels, address ranges and arrows. What Terraform marks as sensitive is always hidden. In the interactive page and `tfdata.json`, other secrets are hidden if they can be recognised, which is not all of them. With `--redact strict` no text of the plan or the code is shown except names, sizes, places, address ranges, ports and versions. `plan.json` has everything in clear. See [Secrets and redaction](../overlays/secrets.md), and [what is sent to AI](../../workflows/ai/privacy.md).

### Can it read our own Git server?

Yes, on any host: `https://git.company.dev/team/infra`, `git@git.company.dev:team/infra.git`, or `git::https://...` and `git::ssh://...` as in Terraform, with `//folder` and `?ref=`. It runs your `git`, so what `git clone` can read, gocasso can. The address goes to that server and nowhere else. [All forms](../inputs/git.md#addresses).

## The diagram

### Why is a resource missing? Why is this one there?

Ask, with the same source flags as for `draw`:

```sh
infra=examples/05-plan-file-ci/infra
gocasso explain aws_lambda_event_source_mapping.worker \
  --source $infra --planfile $infra/plan.json --graphfile $infra/graph.dot
```

[//]: # (output)

```text
...
aws_lambda_event_source_mapping.worker
  Status: not in the graph
...
    10 handle_special_resources (handler aws_lambda_event_source_mapping, operation link_peers_via_intermediary)
       aws_lambda_event_source_mapping.worker is removed
```

The mapping is an arrow in the picture, from the queue to the function. Usual reasons: it only joins others, as here; it is a part of another, such as a listener; it is IAM detail; a `count` is 0 with these variables; or it was planned in another workspace. [Why is this in the diagram?](../shape/explain.md) has more.

Some nodes are in no code: users, the Internet, and guesses such as a log group for each function. The picture has the guesses in a dashed frame, and the graph file does not have them. `--correction KW-07=off` treats them like the rest.

### Why does an arrow point the wrong way?

An arrow points from what depends to what it depends on: from a function to its role. Load balancers are an exception, and point at what they send requests to. `--correction KW-03=off` points some arrows the other way.

### My diagram is too large

Try `--simplified`, then `--detail services`. Remove what does not matter with an [annotation file](../../reference/annotation-format.md#remove). For exploring, the page of `gocasso html` has search and zoom. [Example 15](https://github.com/0xnyn/gocasso/tree/main/examples/15-large-diagrams) shows one project at three levels.

### Does it show what is deployed?

It shows what the code creates. To see where the state differs, use `--state` with `--drift`, as in [Review a change](../../tutorials/reviewing-changes.md#3-what-was-changed-by-hand).

### Can one diagram have two clouds?

No. Draw one for each.

### Can I change the result by hand?

Yes, in [draw.io](../../workflows/drawio/index.md), and later updates keep your changes.

### Is the result always the same?

With `SOURCE_DATE_EPOCH` set, the same source and the same gocasso give the same file. Another version can arrange it differently.

## The program

### How do I install it?

There is no release yet: no package, no image, no download. [Build it](../start/install.md) with Go.

### Which Terraform does it work with?

Terraform 1.4 or later, OpenTofu, and Terragrunt 0.50 or later. None is needed for graph files and plan files.

### Does it work on Windows and Linux?

It is developed and tried by hand on macOS, and its tests pass on Linux. For Windows it only compiles; see [Systems](../start/install.md#systems).

### What is the licence? May I use the diagrams at work?

gocasso is under [AGPL-3.0-only](https://github.com/0xnyn/gocasso/blob/main/LICENSE). The licence is about the program: if you change it and offer it to others, also over a network, you owe them the source.

The icons are not covered by it. They belong to the vendors, whose terms differ, and for some we found none. AWS and Microsoft say that theirs may be used in architecture diagrams. `gocasso icons licenses` prints what we know. This is no legal advice.

### Can I leave the icons out?

Yes: build with `-tags noicons`. Resources are then drawn without pictures.

### A type has no icon

It is drawn by its name only, and a warning says so. [Type coverage](https://github.com/0xnyn/gocasso/blob/main/project/type-coverage.md) lists what has one. Please report what you miss.
