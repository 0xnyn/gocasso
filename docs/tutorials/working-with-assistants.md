---
title: "Work with an AI assistant"
description: "Describe a system, correct the picture, and keep its source."
---

You describe a system, the assistant writes a graph, gocasso draws it. At the end you have a diagram that you never wrote a line for, and its source, to change later.

**You need** gocasso, [built](../guide/start/install.md), and an assistant that can use tools. This tutorial has Claude Code as its example; [other apps](../workflows/ai/mcp-server.md#set-up-your-app) are set up in a file.

## 1. Connect it

In the folder of your project:

[//]: # (skip: it changes the settings of Claude Code)

```sh
claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
```

If the assistant does not find the program, give its full path (`which gocasso`) in place of the second `gocasso`.

To check the server itself without an assistant, there is a script in the [gocasso repository](https://github.com/0xnyn/gocasso/tree/main/examples/11-mcp-assistant). In its top folder:

```sh
mkdir -p diagrams
python3 examples/11-mcp-assistant/session.py diagrams
```

[//]: # (output)

```text
initialize: gocasso
...
render_graph:
  7 nodes, 7 edges
...
```

## 2. Describe a system

> Draw a photo-sharing service on AWS: users reach a load balancer through CloudFront, an ECS Fargate API runs in two availability zones with PostgreSQL, and a Lambda function resizes pictures from a queue. Call it photos.

The assistant writes the graph and gocasso draws it into `diagrams/`. It gets warnings, such as an arrow that would not be drawn, and a small picture to check its own work. You get five files or so: PNG, SVG, draw.io, the graph and, with labels or steps, an annotation file.

## 3. Correct it

Say what is wrong, as you would to a colleague:

> The database should be in subnets of its own. Show how an upload moves through it, as numbered steps.

A diagram of the same name is replaced, unless you have edited it. Then the new one gets a number.

## 4. Draw what you have

> Draw the Terraform in ./infra.

This runs `terraform plan` with the credentials that the assistant's app has. **Only do it with code that you trust**: a plan runs the providers and programs that the code names. For other code, or without credentials, hand over [plan files](./from-terraform-to-pr-comment.md):

> Draw ./infra from plan.json and graph.dot.

## 5. Go on without the assistant

The graph is an ordinary file. The one that the script made:

```sh
gocasso validate diagrams/orders.tvg.json
gocasso draw --source diagrams/orders.tvg.json --annotate diagrams/orders.annotations.yml \
  --format svg --outfile diagrams/orders-again.svg
```

[//]: # (output)

```text
OK: 7 nodes, 7 edges
Wrote diagrams/orders-again.svg
```

Commit the `.tvg.json`, not just the picture.

## Without MCP: the skill

An assistant that can run commands but has no MCP can work from a folder of instructions and examples, [`assets/skill/gocasso-cloud-diagrams`](https://github.com/0xnyn/gocasso/tree/main/assets/skill/gocasso-cloud-diagrams). In the repository, the example graphs and their annotation files are kept elsewhere, so copying that folder alone is not enough: [The agent skill](../workflows/ai/skill.md#install-it) has the commands. `gocasso` has to be on the assistant's PATH.

## What leaves your machine

gocasso sends nothing anywhere. Your assistant sends its model what you write and what the tools return: the graph, warnings and the small picture. So names of resources in your Terraform code reach the model when you have it drawn.

## Next

- [Use with AI assistants](../workflows/ai/assistants.md): tips and more prompts
- [MCP server](../workflows/ai/mcp-server.md): every tool, limits and security
- [The agent skill](../workflows/ai/skill.md), for assistants without MCP
