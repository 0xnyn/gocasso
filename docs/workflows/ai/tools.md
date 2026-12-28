---
title: "The tools"
description: "The seven MCP tools, with their parameters and real requests and results."
---

Use this page to know what your assistant can do, what each tool takes and what it returns. You do not call the tools yourself: ask in words, as in the prompts below.

## Tools

| Tool | Does | Needs |
|---|---|---|
| `diagram_guide` | Returns the graph rules, worked examples, node types, and lists of designs and patterns for one cloud. With `example` or `pattern`, returns one graph | `provider` |
| `render_graph` | Draws a graph that the assistant wrote | `graph` |
| `generate_diagram` | Draws Terraform code, a plan, a `.tvg.json` or a `tfdata.json` | `source` |
| `generate_architecture_graph` | Returns the architecture of a source as data, or only its services with `services_only` | `source` |
| `generate_interactive_html` | Writes a page to explore in a browser | `source` |
| `open_diagram_file` | Opens a file of a diagram on your desktop, or its folder with `reveal` | `path` |
| `diagram_file` | Gives the [view](./view.md#the-diagram-in-the-chat) the content of a file. Apps hide it from the assistant | `path` |

Each parameter is described in the tool's schema, which the assistant reads.

The requests and results below are from a session with the server, with the output folder shown as `/Users/you/shop/diagrams` and long parts left out as `...`. A request is the `name` and `arguments` of a `tools/call`. An argument that is not one of the tool's is refused; `null` counts as left out, and an object or list may also be sent as a string of JSON.

## Diagram results

A diagram result has the paths of the files, not their content, and a preview image of at most 100 KB, which the assistant uses to check its work:

```json
{
  "path": "/Users/you/diagrams/orders.png",
  "format": "png",
  "provider": "aws",
  "title": "Orders",
  "files": { "png": "...", "svg": "...", "drawio": "...", "graph": "..." },
  "warnings": ["..."],
  "next_step": "...",
  "display": "..."
}
```

- `files` always has a PNG, an SVG, a draw.io file and the graph as `.tvg.json`, also the requested format, and with flows, labels or attributes an annotation file. All formats come from one layout.
- `warnings` is there only if something will not look the way the graph reads.
- `next_step` and `display` are for the assistant: what to offer you next, and whether the app already shows the diagram.
- `render_graph` adds `graph_path`, `node_count` and `edge_count`.

`gocasso draw --source orders.tvg.json --annotate orders.annotations.yml` draws the same picture, byte for byte apart from the time in the footer.

### Names and overwriting

| Request | Result |
|---|---|
| With `outfile`, and no such files yet | Written under that name |
| With `outfile`, and gocasso made the existing files and nobody has changed them | Replaced, so a corrected diagram stays in its place |
| With `outfile`, but a file was edited or is not from gocasso | Nothing is touched. The new diagram gets a number, `orders-2` |
| Without `outfile` | Never replaces anything: `architecture`, `architecture-2`, ... |

The `draw` command replaces files without asking, because there you name them yourself. An assistant that picks a name should not cost you a diagram that you arranged by hand.

For Terraform code the provider is added to the name: `orders-aws`.

An `<name>.annotations.yml` that gocasso writes starts with a "Written by gocasso" header and a checksum. When a later run of the same name writes no annotations, gocasso removes the old file only if it wrote it and nobody has edited it since. Otherwise the file stays, with a warning that it was not used for the new diagram and may not fit it.

## diagram_guide

Use it before the assistant writes a graph. It returns the rules of the format for one cloud, two worked examples, every node type, a list of designs (`gallery`) and smaller graphs (`patterns`), and in `setup` whether Git and Terraform are there.

| Parameter | Type | Meaning |
|---|---|---|
| `provider` | string, required | `aws`, `azure` or `gcp`. One provider per diagram |
| `example` | string | A name from `gallery`: returns that design with its `render_graph` arguments |
| `pattern` | string | A name from `patterns`: returns that graph |

```json
{ "name": "diagram_guide", "arguments": { "provider": "aws" } }
```

```json
{
  "provider": "aws",
  "setup": {
    "git": "ok",
    "terraform": "not found: only needed for drawing from Terraform code",
    "ready_for_graphs": true,
    "ready_for_terraform": false,
    "install": ["Terraform: https://developer.hashicorp.com/terraform/install or OpenTofu: https://opentofu.org/docs/intro/install/"]
  },
  "rules": "# gocasso graph format\n\n...",
  "examples": { "three-tier-web": { ... }, "aws-event-driven": { ... } },
  "node_types": ["aws_accessanalyzer_analyzer", "aws_account", "aws_acm", ...],
  "gallery": [ ... ],
  "patterns": [ ... ],
  "next_step": "Start from the closest example, ..."
}
```

Errors name what there is, so the assistant can correct itself:

```text
Unknown provider 'oracle'. Use one of: aws, azure, gcp.
Unknown aws pattern 'nope'. Available: aws-api-gateway-lambda, ..., aws-wordpress-ecs.
```

> Prompt: "Show me the AWS designs that gocasso has for event-driven systems."

## render_graph

Use it to draw a system that you described. The graph is drawn as written; no Terraform runs and nothing is corrected.

| Parameter | Type | Meaning |
|---|---|---|
| `graph` | object, required | Each node address to the list of addresses it connects to or contains, as in a [graph file](../../reference/graph-format.md) |
| `outfile` | string | Name without extension; default `architecture`. Only the last part of a path is used |
| `format` | string | What `path` points to: `png` (default), `svg`, `jpg`, `jpeg`, `gif`, `bmp`, `tif`, `tiff`, `pdf`, `drawio` |
| `title` | string | Heading; default "Cloud Architecture Diagram" |
| `flows` | object | Numbered steps with a legend, by flow name, each with `description` and `steps` of `resource` and `detail` |
| `edge_labels` | object | `"a -> b": "text"`, for arrows the graph has |
| `attributes` | object | Such as `{"aws_vpc.main": {"cidr_block": "10.0.0.0/16"}}`, shown in box labels; `label` renames a node |
| `fontsize`, `iconsize` | integer | Points, at least 1 |
| `preview` | boolean | Include a small picture in the result; default true |

```json
{
  "name": "render_graph",
  "arguments": {
    "graph": {
      "tv_aws_users.customers": ["aws_alb.web"],
      "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
      "aws_subnet.public": ["aws_alb.web"],
      "aws_subnet.private": ["aws_lambda_function.orders"],
      "aws_alb.web": ["aws_lambda_function.orders"],
      "aws_lambda_function.orders": ["aws_dynamodb_table.orders"]
    },
    "title": "Orders",
    "outfile": "orders",
    "edge_labels": { "aws_lambda_function.orders -> aws_dynamodb_table.orders": "Stores" },
    "flows": {
      "place_order": {
        "description": "A customer places an order",
        "steps": [
          { "resource": "tv_aws_users.customers", "detail": "Sends an order" },
          { "resource": "aws_alb.web -> aws_lambda_function.orders", "detail": "Passed to the function" }
        ]
      }
    },
    "attributes": { "aws_vpc.main": { "cidr_block": "10.0.0.0/16" } }
  }
}
```

The result is text and a picture:

```json
{
  "path": "/Users/you/shop/diagrams/orders.png",
  "format": "png",
  "provider": "aws",
  "title": "Orders",
  "files": {
    "png": "/Users/you/shop/diagrams/orders.png",
    "svg": "/Users/you/shop/diagrams/orders.svg",
    "drawio": "/Users/you/shop/diagrams/orders.drawio",
    "graph": "/Users/you/shop/diagrams/orders.tvg.json",
    "annotations": "/Users/you/shop/diagrams/orders.annotations.yml"
  },
  "next_step": "Present the diagram, explaining how requests or data move through it. ...",
  "graph_path": "/Users/you/shop/diagrams/orders.tvg.json",
  "node_count": 7,
  "edge_count": 7,
  "display": "This app has no interactive diagram view. Show the preview image inline if you can; otherwise open files.png for the user with open_diagram_file."
}
```

![The orders diagram: customers, a load balancer and a function in two subnets of a VPC with its address range, a table, and two numbered steps](../../img/ai/mcp-orders.png)

Anything that will not look the way the graph reads comes back in `warnings`. A second request with a log group as the target of an arrow gave:

```json
"warnings": [
  "Arrows between aws_cloudwatch_log_group.orders and aws_lambda_function.orders are not drawn: aws_cloudwatch_log_group is a shared service. List it in aws_group.shared_services to draw it in the Shared Services box."
]
```

A graph that cannot be drawn, or a format that does not exist, is an error:

```text
the graph cannot be drawn:
Graph mixes aws_* and azurerm_* resources; use one cloud provider per graph.

Unsupported format 'bogus'. Supported: svg, png, jpg, jpeg, gif, bmp, tif, tiff, pdf, drawio
```

The preview is at most 100 KB and about 1568 pixels on the longer side. Graphs over [the limits](./mcp-server.md#limits) are refused with the name of the variable that raises them.

> Prompt: "Use gocasso to draw an API behind a load balancer that stores orders in DynamoDB. Call it orders and number the steps of an order."

## Parameters for a source

`generate_diagram`, `generate_architecture_graph` and `generate_interactive_html` take these:

| Parameter | Type | Meaning |
|---|---|---|
| `source` | string, required | Terraform folder, Git URL (`//folder` for a folder in it), `.tvg.json` or `tfdata.json` |
| `planfile`, `graphfile` | string | A plan as JSON and its `terraform graph` file. With both, Terraform is not run |
| `varfile` | list | `.tfvars` files |
| `workspace` | string | Terraform workspace; default `default` |
| `upgrade` | boolean | Run `terraform init -upgrade` |
| `mockcreds` | boolean | Plan with placeholder credentials |
| `annotate` | string | Path of an annotation file |
| `simplified` | boolean | Leave out networks, IAM detail and copies |
| `compat`, `corrections` | string, list | `terravision` switches all corrections off; `["KW-01=off"]` changes one |
| `redact` | string | `strict` returns and draws names, but no other texts from the plan or the code, and `key-1` in place of a `for_each` key; see [Secrets and redaction](../../guide/overlays/secrets.md#strict-mode). A server that was started with `--redact strict` does that for every request |
| `stack`, `stack_plans`, `stack_map`, `group_by` | string | Several root modules in one diagram |

The three tools that take a `source` apply the corrections that gocasso applies by default, as the command line does. `compat: "terravision"` switches that off and `corrections: ["KW-01=off"]` changes one; `corrections` in the result has those that were `active` and those that `changed` something. See [Corrections](../../guide/shape/corrections.md).

They also draw several root modules as one diagram: `stack` is a manifest or a folder of Terragrunt units, `stack_plans` a folder with plans that exist, `stack_map` a file with more links, and `group_by: "unit"` draws a box for each unit. `source` stays required; `stack` wins over it. What the diagram can only show coarsely, and units that failed, are in `warnings`. See [Several root modules in one diagram](../../guide/inputs/stacks.md).

Relative paths start from the folder in which the server was started. Without `planfile` and `graphfile`, a folder is planned with your credentials, which can take minutes.

## generate_diagram

Use it to draw what Terraform code would create. It takes the source parameters and:

| Parameter | Type | Meaning |
|---|---|---|
| `outfile`, `format`, `title`, `preview`, `flows`, `edge_labels`, `fontsize`, `iconsize` | | As for `render_graph`. For Terraform code the provider is added to the name |
| `detail` | string | `full` (default), `standard` (as `simplified`) or `services` (one icon for each type) |
| `use_tf_names`, `use_resource_names` | boolean | Label nodes with Terraform addresses, or with the names in the code |

In `flows` and `edge_labels`, name nodes as they appear in the `.tvg.json` graph of an earlier render, which can differ from the Terraform addresses. A saved `gocasso.ai.yml` of [AI suggestions](./suggestions.md) is used as `draw` uses it; the server never calls a model.

```json
{
  "name": "generate_diagram",
  "arguments": {
    "source": "./infra",
    "planfile": "infra/plan.json",
    "graphfile": "infra/graph.dot",
    "outfile": "shop",
    "title": "Shop"
  }
}
```

```json
{
  "path": "/Users/you/shop/diagrams/shop-aws.png",
  "format": "png",
  "provider": "aws",
  "title": "Shop",
  "files": {
    "png": "/Users/you/shop/diagrams/shop-aws.png",
    "svg": "/Users/you/shop/diagrams/shop-aws.svg",
    "drawio": "/Users/you/shop/diagrams/shop-aws.drawio",
    "graph": "/Users/you/shop/diagrams/shop-aws.tvg.json"
  },
  "next_step": "Present the diagram, ...",
  "corrections": { "active": ["KW-01", "KW-03", ...], "changed": ["KW-01", "KW-03", "KW-05", "KW-07", "KW-08", "KW-156", "KW-197"] },
  "display": "..."
}
```

A preview picture follows, as for `render_graph`. A folder that is not there gives `Source directory not found: /Users/you/shop/nothing`. Errors of Terraform come back as the tool's error.

> Prompt: "Draw the Terraform in ./infra from plan.json and graph.dot."

## generate_architecture_graph

Use it when the assistant should reason about an architecture without a picture. It takes the source parameters and:

| Parameter | Type | Meaning |
|---|---|---|
| `services_only` | boolean | Return only the list of service types, which is much smaller |

```json
{
  "name": "generate_architecture_graph",
  "arguments": { "source": "./infra", "planfile": "infra/plan.json", "graphfile": "infra/graph.dot", "services_only": true }
}
```

```json
{
  "services": ["aws_apigatewayv2_api", "aws_apigatewayv2_integration", "aws_apigatewayv2_route", "aws_dynamodb_table", "aws_group", "aws_iam_role", "aws_lambda_function", "aws_sns_topic", "aws_sqs_queue"],
  "count": 9,
  "provider": "aws",
  "corrections": { "active": [...], "changed": [...] }
}
```

Without `services_only` it returns `graphdict`, `node_count`, `edge_count`, `provider` and `corrections`. `graphdict` maps each address to the addresses it connects to or contains, as [`gocasso graph`](../../guide/output/graph-json.md) writes it. No files are written.

> Prompt: "Which AWS services does the code in ./infra use?"

## generate_interactive_html

Use it for a page that a person explores: every resource can be clicked and searched, and it works offline. Best from Terraform code, as a graph file has no attributes to show. It takes the source parameters, `outfile`, `title`, `detail`, `fontsize`, `iconsize`, `use_tf_names`, `use_resource_names` and:

| Parameter | Type | Meaning |
|---|---|---|
| `statefile` | string | Terraform state saved with `terraform show -json` or `state pull`, to show deployed values. gocasso never fetches state |
| `security` | string | `auto`, `checkov` or `trivy`: mark findings of a scanner that is installed on your machine |

```json
{
  "name": "generate_interactive_html",
  "arguments": { "source": "./infra", "planfile": "infra/plan.json", "graphfile": "infra/graph.dot", "outfile": "shop" }
}
```

```json
{
  "path": "/Users/you/shop/diagrams/shop-aws.html",
  "provider": "aws",
  "next_step": "Open the page with open_diagram_file. ...",
  "corrections": { "active": [...], "changed": [...] }
}
```

Notes about the source, the state file and the scan are in `messages`.

> Prompt: "Make an interactive page of ./infra and open it."

## open_diagram_file

Use it to open a result in its default app: the image viewer, draw.io or the browser.

| Parameter | Type | Meaning |
|---|---|---|
| `path` | string, required | A path from the `files` or `path` of a result |
| `reveal` | boolean | Show the file in its folder instead; default false |

```json
{ "name": "open_diagram_file", "arguments": { "path": "/Users/you/shop/diagrams/orders.drawio", "reveal": true } }
```

```json
{ "opened": "/Users/you/shop/diagrams/orders.drawio", "reveal": true }
```

Only files that gocasso made can be opened:

```text
not a file that gocasso made; pass a path from the files of a diagram result
```

> Prompt: "Show me the draw.io file in its folder."

## diagram_file

The [view](./view.md) calls it to load the SVG and the graph. Apps that show views hide it from the assistant.

| Parameter | Type | Meaning |
|---|---|---|
| `path` | string, required | A path from the `files` of a result |

```json
{ "name": "diagram_file", "arguments": { "path": "/Users/you/shop/diagrams/orders.annotations.yml" } }
```

```json
{
  "name": "orders.annotations.yml",
  "mimeType": "application/yaml",
  "text": "# Written by gocasso with the diagram of this name, and removed when that is drawn\n# again without annotations. Once you edit it, it is yours and stays.\n# sha256: 7dbfe8d2...\nformat: \"0.3\"\ntitle: Orders\nflows:\n  place_order:\n..."
}
```

A binary file comes as base64 in `blob` instead of `text`. It returns files up to 20 MB, and refuses one that gocasso did not write or that has changed since. There is no prompt for it: the assistant reads the paths in a result itself.
