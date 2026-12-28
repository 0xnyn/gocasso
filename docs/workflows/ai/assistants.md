---
title: "Use gocasso with AI assistants"
sidebarTitle: "What to ask for"
description: "Prompts that work, from a description or from Terraform code."
---

Ask your assistant for a cloud architecture diagram in plain words, and gocasso draws it with the icons of AWS, Azure or Google Cloud, grouped into networks, subnets, zones and resource groups.

gocasso runs on your computer. Nothing is uploaded beyond the conversation that you already have with your assistant.

## Set up

1. [Install gocasso](../../guide/start/install.md). To draw Terraform code, install Terraform or OpenTofu as well.
2. Connect your assistant to the [MCP server](./mcp-server.md#set-up-your-app). For Claude Code:

    ```sh
    claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
    ```

An assistant without MCP can use the [skill](./skill.md). [Example 11](../../examples/11-mcp-assistant.md) shows a whole session with the server.

## From a description to a diagram

> Draw an AWS three-tier architecture: a React front end on CloudFront and S3, an ECS Fargate API behind a load balancer across two availability zones, SQL Server on RDS Multi-AZ, and images in ECR.

The assistant writes a graph, a short JSON file with each resource and what it connects to or sits in. gocasso draws it, and the assistant checks the picture before it shows it to you. You get a PNG, an SVG, a draw.io file to rearrange by hand, and the graph itself, to change and draw again.

Then go on:

- "Put the database in its own subnet." "Draw the same thing on Azure."
- "Show how a request moves through it." The steps appear as numbered circles with a legend.
- "Label the connections."

## From Terraform code to a diagram

> Draw the architecture of the Terraform in ./infra.

The diagram comes from `terraform plan`, so conditions, `count`, `for_each` and modules are resolved: it shows what the code would create, not what an assistant makes of it.

A plan may need cloud credentials. Without any, gocasso tries placeholder ones, which do for most code on AWS, Google Cloud and Azure. You can also make the plan where the credentials are, and hand over the files:

```sh
terraform plan -out=tfplan.bin
terraform show -json tfplan.bin > plan.json
terraform graph > graph.dot
```

> Draw ./infra from plan.json and graph.dot.

Then ask for more: "Make an interactive page of it." "Mark the security findings", if Checkov or Trivy is installed.

## From a diagram to Terraform

> Write the Terraform for this architecture.

The assistant writes the code. Treat it as a first draft: review it, and run `terraform plan` yourself before you apply anything. If the design has flows or labels, the assistant also writes a `terravision.yml` next to the code, which gives later diagrams of that code the same title, flows and labels.

## What can go wrong

If the assistant does not list gocasso's tools, see [troubleshooting the server](./mcp-server.md#troubleshooting).

## Tips

- **One cloud per diagram.** Ask for one diagram for each cloud.
- **Busy is normal.** gocasso draws every connection. For an overview, ask for a simplified version.
- **If something looks wrong, say what**: "the NAT gateway should be in the public subnet". The assistant changes the graph and draws it again.
- **Keep the graph.** The `.tvg.json` file is the source of the diagram. Commit it next to your documentation.
- **Name your diagrams.** A diagram with the same name replaces the last one, unless you edited its files. See [names and overwriting](./tools.md#names-and-overwriting).
