---
title: "AI assistants"
sidebarTitle: "Overview"
description: "Three ways to use gocasso with AI, and how to choose."
---

Use these pages to draw from a description in plain words, or to add a title, labels and numbered steps with a language model.

## Three ways

| Way | Who does what | You need |
|---|---|---|
| [MCP server](./mcp-server.md) | Your assistant calls gocasso's tools, looks at the picture and corrects it | An app that speaks MCP and can start a program on your computer |
| [A graph file](./graph-file.md), with the [skill](./skill.md) | The assistant writes a short JSON file; gocasso draws it | Any assistant. With the skill, one that can run commands |
| [AI suggestions](./suggestions.md) | gocasso asks a model for a title, arrow labels and flows for a diagram that it made | Ollama, AWS Bedrock or an OpenAI-compatible server |

## Which one

- **You want to talk about a system and get a diagram.** Use the [MCP server](./mcp-server.md). In Claude Code it is one command:

```sh
claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
```

- **Your assistant has no MCP but runs commands.** Give it the [skill](./skill.md).
- **It can only write text**, such as a chat in a browser. Ask it for a [graph file](./graph-file.md) and draw it yourself.
- **You have Terraform code and want words on the picture.** Use [AI suggestions](./suggestions.md): the model adds labels to a diagram that comes from your code, and cannot change what is in it.
- **Nothing may leave your machine.** Read [what is sent](./privacy.md) first.

## Pages

<CardGroup cols={2}>
  <Card title="Set up the MCP server" href="/workflows/ai/mcp-server">
    Your app, the flags, limits and troubleshooting
  </Card>
  <Card title="The tools" href="/workflows/ai/tools">
    All seven, with real requests and results
  </Card>
  <Card title="The view inside the chat" href="/workflows/ai/view">
    What apps with MCP Apps show
  </Card>
  <Card title="What to ask for" href="/workflows/ai/assistants">
    Prompts and tips
  </Card>
  <Card title="The agent skill" href="/workflows/ai/skill">
    For assistants without MCP
  </Card>
  <Card title="Write a graph file" href="/workflows/ai/graph-file">
    From words to a picture, step by step
  </Card>
  <Card title="AI suggestions" href="/workflows/ai/suggestions">
    Labels and flows from a model
  </Card>
  <Card title="What is sent" href="/workflows/ai/privacy">
    What leaves your machine, and how to check
  </Card>
</CardGroup>

There is also a [tutorial](../../tutorials/working-with-assistants.md) that goes through the MCP server step by step.
