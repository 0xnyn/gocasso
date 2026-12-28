# MCP server: differences from TerraVision

The user side is in [MCP server](../../docs/workflows/ai/mcp-server.md).

## Differences from TerraVision

- An edited or foreign file is never overwritten (above). TerraVision overwrites.
- Files are named `orders.png`, not `orders.dot.png`, like those of `gocasso draw`. There is no `dot` format.
- `generate_architecture_graph` returns what `gocasso graph` writes: each node only in its innermost box.
- `generate_interactive_html` also takes a graph file, like `gocasso html`.
- `setup` in `diagram_guide` does not mention Graphviz, which gocasso does not use.
- If no app opens draw.io files, `open_diagram_file` says where the file is. TerraVision opens app.diagrams.net with the diagram in the address.
- `diagram_file` returns only files that gocasso wrote and nobody has changed. TerraVision returns any JSON or YAML file in the output folder.
