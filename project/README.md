# project

How gocasso is built, and how we know that it does what it says. None of this is part of the documentation site: what a user can control is in [docs/](../docs/index.md).

| Part | What it is |
|---|---|
| [internals/](internals) | One page for each part that has one: how it works inside, how it is checked, measurements, how to add to it, and how it differs from TerraVision: [ingest](internals/ingest.md), [source](internals/source.md), [rendering](internals/rendering.md), [overlays](internals/overlays.md), [explain](internals/explain.md), [stacks](internals/stacks.md), [corrections](internals/corrections.md) (what each changes in the test cases), [AI suggestions](internals/ai-suggestions.md), [MCP server](internals/mcp-server.md) |
| [parity.md](parity.md) | What is compared with TerraVision, and the result |
| [performance.md](performance.md) | Speed and memory, measured |
| [type-coverage.md](type-coverage.md) | Which resource types the rule and icon tables know (generated) |

Comments in the code also name `planning/`, `decisions/`, `spikes/`, `qa/` and `releasing.md`. Those are internal notes of the maintainers and not in the repository.
