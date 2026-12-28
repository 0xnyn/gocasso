---
name: gocasso-cloud-diagrams
description: "Draw cloud architecture diagrams for AWS, Azure or GCP with the official provider icons, using gocasso. Use whenever the user asks to draw, diagram, sketch or visualize a system on AWS, Azure or Google Cloud, or one built from their services (Lambda, DynamoDB, S3, EC2, EKS, RDS, API Gateway, Azure Functions, App Service, AKS, Cosmos DB, Cloud Run, GKE, BigQuery and the like), even if they never say 'cloud', 'diagram' or a tool name; also for a diagram of Terraform code. Prefer it over Mermaid, PlantUML, hand-written SVG or ASCII, which have no official icons or VPC and subnet grouping. Not for diagrams that are not cloud infrastructure (sequence diagrams, flowcharts, class or ER diagrams, code structure, org charts, on-premises-only networks): use Mermaid or similar for those. Works from Terraform code, or without it from a small JSON graph that you write."
license: AGPL-3.0-only
metadata:
  author: gocasso
  homepage: https://github.com/0xnyn/gocasso
  version: "0.0.0-dev"
---

# gocasso cloud architecture diagrams

gocasso draws cloud architecture diagrams with the AWS, Azure and GCP icons, and groups resources into VPCs, subnets, resource groups, regions and zones the way a cloud architect would. It is one program with nothing else to install.

## When to use it, and when not

Use it for pictures of AWS, Azure or GCP infrastructure: which services exist, where they sit in the network, and how they connect.

Sequence diagrams, flowcharts, class or ER diagrams, code structure, org charts and on-premises-only networks are better drawn with Mermaid or similar. A request flow through the infrastructure belongs on the diagram itself, as numbered steps ("Flows" below).

## If the gocasso MCP tools are available, use them

If you can call `diagram_guide` and `render_graph`, use them instead of the command line, and skip Install, `gocasso validate`, and the files under `references/` and `examples/`:

- `diagram_guide(provider)` returns the graph rules, worked examples, the node types, and lists of designs and patterns. `diagram_guide(provider, example=<name>)` returns one design with its title, address ranges, labels and flows as `render_graph` arguments.
- `render_graph(graph, outfile="three_tier", title=...)` checks the graph, returns warnings and a preview image, and saves a PNG, an SVG, a draw.io file and the graph.
- `generate_diagram(source, ...)` does the same from Terraform code.

Everything else here still applies: the rules, "Check every render" and "Deliver the result".

## Decide which path

| Situation | Path |
|---|---|
| The user has Terraform code (a folder, a Git URL) | A: derive the diagram from the code |
| The user describes an architecture, or you designed one | B: write a JSON graph and draw it |

Path B needs only gocasso. Path A also needs Terraform 1.x or OpenTofu on PATH.

## Install (once)

Check with `gocasso version`. If it is missing, ask the user before installing:

| System | Command |
|---|---|
| macOS with Homebrew | `brew install --cask 0xnyn/tap/gocasso` |
| macOS, Linux | `curl -fsSL https://raw.githubusercontent.com/0xnyn/gocasso/main/install.sh \| sh` |
| Any, with Go | `go install github.com/0xnyn/gocasso/cmd/gocasso@latest` |
| Windows and others | the archive from https://github.com/0xnyn/gocasso/releases |

## Path A: from Terraform code

```bash
gocasso draw --source ./path/to/terraform --format png,svg,drawio --outfile architecture
```

`gocasso draw --help` lists what this version accepts. If the code cannot be planned here, ask for plan files (`--planfile`, `--graphfile`). Only if there are none, write a graph from the code (path B), and tell the user that the diagram is your reading of the code, not the result of a plan.

- gocasso runs `terraform init` and `terraform plan`, which download providers and modules. It never applies anything.
- The diagram comes from the code and its variable files, so any environment can be drawn without access to its account. The exceptions are data sources that look up existing resources, `terraform_remote_state` and `assume_role`: those need real credentials; read-only ones are enough.
- Without any credentials, a plan is tried again with placeholder ones; `--mockcreds` asks for them at once. The diagram then shows what the code creates, but nothing that only the cloud knows; tell the user. The providers `azuread` and `azapi` need a login.
- A repository whose root is a reusable module plans no resources. Draw a folder that uses the module instead (`examples/`, `environments/prod`).

For a page to explore in a browser, where every resource can be clicked: `gocasso html --source <source> --show`. Add `--state state.json` for deployed values when the user has a Terraform state saved with `terraform show -json` (never open or paste the state yourself), and `--security auto` to mark the findings of Checkov or Trivy when one is installed. Secrets are hidden as far as they can be recognised.

For the structure as data: `gocasso graph --source <source> --outfile architecture.tvg.json`.

## Path B: from a JSON graph

1. Write a JSON object where each key is a node address `<terraform_resource_type>.<name>` and each value is the list of addresses it connects to or contains. `references/graph-format.md` has all rules, `references/node-types.md` all types.
2. Save it as `<name>.tvg.json` in the user's working directory or a folder they name, never in a temporary folder: the files are the deliverable.
3. Check it: `gocasso validate <name>.tvg.json`. Errors mean that it cannot be drawn. Each `WARNING` is something that will not draw the way it reads: fix it, or accept it if it is intended.
4. Draw it:

   ```bash
   gocasso draw --source <name>.tvg.json --format png,svg,drawio --outfile <name> --title "Order Platform"
   ```

   This writes `<name>.png`, `<name>.svg` and `<name>.drawio`, and replaces files with those names.
5. Look at the PNG ("Check every render"), then deliver it ("Deliver the result").

Minimal example:

```json
{
  "tv_aws_users.users": ["aws_cloudfront_distribution.cdn"],
  "aws_cloudfront_distribution.cdn": ["aws_s3_bucket.static_site", "aws_alb.api"],
  "aws_vpc.main": ["aws_subnet.public~1", "aws_subnet.private~1"],
  "aws_subnet.public~1": ["aws_alb.api"],
  "aws_subnet.private~1": ["aws_lambda_function.orders"],
  "aws_alb.api": ["aws_lambda_function.orders"],
  "aws_lambda_function.orders": ["aws_dynamodb_table.orders", "aws_sqs_queue.events"],
  "aws_group.shared_services": ["aws_cloudwatch_log_group.orders"]
}
```

Rules that matter most:

- **One provider per graph.** Mixing `aws_*`, `azurerm_*` and `google_*` is an error.
- **Pick the specific type**: `aws_alb` or `tv_aws_nlb`, not `aws_lb`; `aws_ecs_fargate`, not `aws_ecs_service`; `tv_aws_rds_postgres`, `tv_aws_rds_sqlserver` and so on, not `aws_db_instance`; `aws_eks_cluster` for an EKS cluster.
- **Containers list their children.** Networks, subnets, zones, regions and resource groups are containers, and so are some types that read like services: `aws_autoscaling_group`, `aws_security_group`, `google_container_cluster`, `google_compute_instance_group`.
- **Arrows to containers and to shared services** (log groups, registries, keys, Key Vault) are not drawn. Point at a node inside the container; list shared services in `aws_group.shared_services` or `azurerm_group.shared_services`.
- **A node sits in one container**, the innermost. For one per zone, use numbered copies, `aws_alb.web~1` and `aws_alb.web~2`, and point at the copies.
- **External actors**: `tv_aws_users`, `tv_aws_internet`, `tv_azurerm_users`, `tv_azurerm_internet`, `tv_gcp_users_icon`.
- **Names become labels**: lowercase snake_case.

Start from the closest of the 59 designs in `examples/gallery/` (`index.json` describes them: three-tier, streaming, MLOps, IoT, hybrid networks, multi-region, SaaS, payments and more) and keep its level of detail: zones, public and private subnets, the path to the internet, shared services. Each comes with an `.annotations.yml` for `--annotate`. `examples/patterns/` has 26 smaller graphs for single services (EKS, Step Functions, SageMaker, GKE, AKS), made by TerraVision from real Terraform.

## Flows: numbered steps, offered after the diagram

Numbered badges with a legend show how a request or data moves. The format is rule 10 of `references/graph-format.md`: pass `flows` to the MCP tools, or put a `flows:` section in a YAML file and add `--annotate <file>`.

- **The user asks how something moves**: include flows in the first render.
- **Otherwise** deliver the plain diagram, explain the flow in your reply, and end with one line: "Want me to add this flow to the diagram as numbered steps, and label the connections?" On a yes, draw the same graph again with the steps you explained.
- **Edge labels** ("Reads secrets") go on arrows the graph already has. Offer them together with the flows.
- Keep it to one or two flows of a few steps each, and fix any step that a warning says draws no badge.

## Check every render, and fix the input

gocasso draws exactly what it is given. When a diagram looks wrong, the cause is almost always in the graph: a node missing from its container, a wrong type, a missing connection.

- **Before the first render**, check that every service the user asked for is there with its specific type, that each zone has its copies, and that every node is listed under the container you meant.
- **Look at every render before showing it**, re-renders included. Compare the image with the graph, fix the JSON and draw again. Do not change or work around gocasso.
- **Busy is fine.** Do not drop nodes or connections to make the picture tidier. If the user wants it simpler, offer `--simplified`, or the draw.io file to rearrange by hand.
- **Edit only what you mean to.** An address can appear in several lists: under each node that connects to it and under its container. To remove one connection, delete the address from that one list, never by search and replace.
- **If you are sure the graph is right** and the image still disagrees, stop and tell the user what you expected and what you see.

## Deliver the result, without being asked

As soon as a render passes your check, do all of this in the same reply:

1. **Show the diagram.** Show the PNG inline if your interface can; otherwise open it in the user's image viewer. With the MCP server, the result's `display` says whether the app already shows it. If it does, do not open it as well; if not, use `open_diagram_file`.
2. **Show the JSON graph** (path B) in a `json` code block.
3. **List the files** with their paths: the PNG, the SVG, the draw.io file to edit by hand, the `.tvg.json` graph to change and draw again, and the annotation file if there is one.
4. **Summarise** in one or two lines what the diagram shows.
5. **Offer the next step** in one line: the flow as numbered steps if the diagram has none; for a design, writing Terraform for it; for a diagram of Terraform code, the interactive page. Do none of them before the user says yes.

**If the user asks for Terraform** for a design:

- Write code that creates the resources, zones and connections in the diagram, with the address ranges in the code. Do not promise to check it with a diagram: that runs `terraform plan`, which may need cloud credentials.
- If the diagram has flows, edge labels or logical groups, also write `terravision.yml` in the Terraform folder from the `.annotations.yml`. Keep the title. Rename every node to the Terraform address that creates it (`aws_ecs_fargate.api` becomes `aws_ecs_service.api`; `aws_alb.web~1` becomes the one resource). Add external actors under `add:`, since Terraform has none, and logical groups under `add:` with their members under `connect:`.

## Troubleshooting

- `Graph mixes aws_* and azurerm_* resources`: write one graph per provider.
- An arrow is missing: it points at a container or a shared service. Run `gocasso validate`.
- An icon is blank: the type is not in `references/node-types.md`. The warning suggests the closest ones.
- The diagram is too big: add `--simplified`, or keep fewer numbered copies.

## Licence and credits

AGPL-3.0-only. Credits are in [CREDITS.md](https://github.com/0xnyn/gocasso/blob/main/CREDITS.md).
