---
title: "The agent skill"
description: "A folder of instructions and examples for assistants that run commands."
---

Use the skill, a folder of instructions, rules and examples, when your assistant can run commands but has no MCP, or when you want it to know gocasso's rules without a server.

## MCP or the skill

| | MCP server | Skill |
|---|---|---|
| The assistant | Calls tools | Runs `gocasso` in a terminal and writes files |
| It needs | An app that speaks MCP | An app that reads skills, such as Claude Code, and may run commands |
| Picture check | The result carries a small preview | It opens the PNG itself |
| View in the chat | In apps with MCP Apps | No |
| Files | In the server's output folder; edited files are not overwritten | Wherever it saves them; `gocasso draw` replaces files of the same name |

The MCP server gives the same material to every app that connects to it, through [`diagram_guide`](./tools.md#diagram_guide), so with MCP you do not need the skill. If both are there, the skill says to use the tools.

## Install it

The assistant needs `gocasso` on its `PATH`. From the first release it is a download, `gocasso-cloud-diagrams.zip`; unpack it where your assistant looks for skills, for example `~/.claude/skills/`.

Until then, put it together from a copy of the repository. In its top folder, for Claude Code in all your projects:

```sh
skill="$HOME/.claude/skills/gocasso-cloud-diagrams"
mkdir -p "$skill/examples/gallery" "$skill/examples/patterns"
cp testdata/graphs/gallery/* "$skill/examples/gallery/"
cp testdata/graphs/patterns/* "$skill/examples/patterns/"
cp testdata/render/annotations/*.annotations.yml "$skill/examples/gallery/"
cp -R assets/skill/gocasso-cloud-diagrams/. "$skill/"
ls "$skill/examples/gallery" | grep -c 'tvg.json'
```

[//]: # (output)

```text
59
```

The order matters: the last copy replaces some example graphs with corrected ones. For one project only, use `.claude/skills/gocasso-cloud-diagrams` in it instead. [Claude Code's documentation of skills](https://code.claude.com/docs/en/skills) has the other places; other assistants have their own.

## What it teaches

- When to draw with gocasso and when to use Mermaid or something else.
- Two ways to a diagram: from Terraform code with `gocasso draw --source`, or a graph file that it writes, checks with `gocasso validate` and draws.
- The rules of the [graph format](../../reference/graph-format.md), all node types, 59 designs to start from and 26 smaller patterns.
- To look at every picture before it shows it, and to fix the graph, not gocasso.
- What to give you: the picture, the graph, the file paths, and one offer of a next step.
- Not to open or paste a Terraform state file.

Then ask as usual: "Draw our order service on AWS: CloudFront, a load balancer, two Lambda functions and DynamoDB." If it does not use the skill, name it: `/gocasso-cloud-diagrams` in Claude Code.

## What can go wrong

- `gocasso` is not found: the assistant needs it on its `PATH`.
- The example graphs are missing or do not draw as expected: copy them in the order above.

## Plugins

There are also [plugin files](https://github.com/0xnyn/gocasso/tree/main/integrations) for Claude Code, Codex and Gemini CLI. They are not published yet.

## Next

- [Let an assistant write a graph file](./graph-file.md)
- [What is sent](./privacy.md)
