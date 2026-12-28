---
title: "gocasso"
sidebarTitle: "Home"
description: "Visualize your Terraform infrastructure. Explore your cloud architecture through interactive diagrams, shareable PNGs, and editable draw.io files."
---

![gocasso: a gopher in a beret painting a cloud architecture diagram from Terraform code](./img/banner.jpg)

gocasso lets Terraform or OpenTofu plan your code, works out what contains what and what connects to what, and draws it for AWS, Azure and Google Cloud as PNG, SVG, PDF, draw.io or an interactive page. It never applies anything and writes nothing into your code.

![An API on Amazon ECS with Fargate, Aurora and ElastiCache in two availability zones, drawn by gocasso](./img/hero-aws-ecs-fargate.png)

## Three commands

No release has been published yet, so you build it. You need [Go](https://go.dev/dl/) 1.21 or later, but no Terraform, no cloud account and no network for the third command:

```sh
git clone https://github.com/0xnyn/gocasso && cd gocasso
go build -o bin/ ./cmd/gocasso
./bin/gocasso draw --source testdata/graphs/gallery/aws-ecs-fargate-api.tvg.json \
  --annotate testdata/render/annotations/aws-ecs-fargate-api.annotations.yml
```

This writes `architecture.png`, the diagram above (its arrangement can differ). [Install](./guide/start/install.md) has the details, and [Your first diagram](./guide/start/first-diagram.md) goes on with your own code.

## Popular tasks

- [Draw my Terraform without cloud credentials](./guide/inputs/mockcreds.md)
- [Show the diagram on every pull request](./workflows/ci/pull-request.md)
- [Edit a diagram in draw.io and keep the edits](./workflows/drawio/editing.md)
- [Let Claude, or another assistant, draw](./workflows/ai/mcp-server.md)
- [Draw several root modules as one](./guide/inputs/stacks.md)
- [Keep secrets out of pages and prompts](./guide/overlays/secrets.md)
- [Find out why an arrow is there](./guide/shape/explain.md)

## Where to go

<CardGroup cols={2}>
  <Card title="Draw from your source" href="/guide/inputs/index">
    A Terraform folder, a Git repository, plan files, a graph file, several root modules
  </Card>
  <Card title="Shape the diagram" href="/guide/shape/detail">
    Detail, labels, annotations, corrections, layout
  </Card>
  <Card title="Show more on it" href="/guide/overlays/plan-changes">
    Plan changes, drift, costs, security findings
  </Card>
  <Card title="Pictures, pages and data" href="/guide/output/pictures">
    PNG, SVG, PDF, HTML and the graph as JSON
  </Card>
  <Card title="draw.io" href="/workflows/drawio/index">
    Edit a diagram by hand and keep the edits
  </Card>
  <Card title="AI assistants" href="/workflows/ai/index">
    Ask an assistant to draw
  </Card>
  <Card title="CI/CD" href="/workflows/ci/index">
    Draw in a pipeline
  </Card>
  <Card title="Tutorials" href="/tutorials/first-diagram">
    Step by step, from the first picture to a pull request
  </Card>
  <Card title="Examples" href="/examples">
    See what it can draw
  </Card>
  <Card title="Reference" href="/reference/cli/gocasso">
    Commands, files, variables and exit codes
  </Card>
</CardGroup>

**Stuck?** [Troubleshooting](./guide/help/troubleshooting.md), [questions and answers](./guide/help/faq.md), and for users of TerraVision [how to move over](./guide/help/terravision.md).

**Looking something up?** [Configuration file](./reference/configuration.md), [environment variables](./reference/environment.md), [exit codes](./reference/exit-codes.md), [graph file format](./reference/graph-format.md), [annotation file format](./reference/annotation-format.md), [supported resources](./reference/rules.md), [icons](./reference/icons.md), [corrections](./reference/corrections.md).
