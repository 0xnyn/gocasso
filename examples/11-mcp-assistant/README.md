# With an AI assistant, over MCP

`gocasso mcp` lets an assistant draw. You describe a system in words, the assistant writes the [graph](../01-quickstart-graph-file), gocasso draws it, and the assistant looks at the picture before it shows you.

![What the scripted session below draws](output/orders.png)

## Set it up

gocasso must be built already; there is no release to install. Use the full path of your build where the app does not know your terminal's PATH.

**Claude Code**, in the folder of your project:

<!-- skip: it changes the settings of Claude Code -->
```sh
claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
```

**Claude Desktop**: Settings > Developer > Edit Config, then add what is in [claude_desktop_config.json](claude_desktop_config.json) and restart the app.

**VS Code**: copy [vscode-mcp.json](vscode-mcp.json) to `.vscode/mcp.json`.

[MCP server](../../docs/workflows/ai/mcp-server.md#set-up-your-app) has more apps, and what to do when one does not find the program.

## See what goes over the wire

[session.py](session.py) does what an app does: it starts the server, says hello, asks for the tools and has a graph drawn. No assistant and no account are involved.

```sh
folder=$(mktemp -d)
python3 examples/11-mcp-assistant/session.py "$folder"
cp "$folder/orders.png" examples/11-mcp-assistant/output/
```

<!-- output -->
```text
initialize: gocasso
tools/list:
  diagram_file
  diagram_guide
  generate_architecture_graph
  generate_diagram
  generate_interactive_html
  open_diagram_file
  render_graph
render_graph:
  7 nodes, 7 edges
  annotations: orders.annotations.yml
  drawio: orders.drawio
  graph: orders.tvg.json
  png: orders.png
  svg: orders.svg
  preview for the assistant: image/png
```

Every request gives a PNG, an SVG, a draw.io file and the graph, to change and draw again.

## Prompts to try

- "Draw an API on ECS Fargate behind a load balancer in two availability zones, with PostgreSQL and a queue for slow work."
- "Show how a request moves through it, as numbered steps."
- "Put the database in subnets of its own."
- "Draw the Terraform in ./infra." This plans the code, with your credentials if there are any. Only do it with code that you trust.
- "Draw ./infra from plan.json and graph.dot." This runs nothing.

We have not tried these with every assistant, and what you get depends on the model. The session above is what is tested.
