<p align="center">
  <img src="media/banner.png" alt="gocasso: a gopher in a beret painting a cloud architecture diagram from Terraform code" width="100%">
</p>

# gocasso

**Visualize your Terraform infrastructure.**<br>
Explore your cloud architecture through interactive diagrams, shareable PNGs, and editable draw.io files.

gocasso reads Terraform, OpenTofu or Terragrunt code and draws the architecture: VPCs, zones and subnets as nested boxes, every resource with its AWS, Azure or Google Cloud icon, and arrows for what talks to what. It is one program with nothing else to install. It never applies anything, writes nothing into your code, and for most code needs no cloud login.

![An API on Amazon ECS with Fargate, Aurora and ElastiCache in two availability zones, drawn by gocasso](docs/img/hero-aws-ecs-fargate.png)

Nobody arranged this picture by hand. It is drawn from a description of the infrastructure, and the numbered steps come from a few lines of YAML.

> **Status: pre-release.** Nothing is published yet: no Homebrew formula, no container image, no binaries. Build it from source, as below. Commands and output can still change.

## Try it in 60 seconds

You need [Go](https://go.dev/dl/) 1.21 or later, which downloads the exact version that gocasso is built with, and a copy of this repository. In its top folder:

```sh
go build -o bin/ ./cmd/gocasso
export PATH="$PWD/bin:$PATH"
gocasso draw --source testdata/graphs/gallery/aws-ecs-fargate-api.tvg.json \
  --annotate testdata/render/annotations/aws-ecs-fargate-api.annotations.yml
```

That writes the picture above into `architecture.png`, without Terraform, a cloud account or a network. (The arrangement can differ a little.) Then draw your own code, with `terraform` or `tofu` installed:

```sh
gocasso draw --source path/to/your/terraform --mockcreds
```

`--mockcreds` plans with placeholder credentials, so no cloud login is needed. It does not work for code that looks up existing resources; for that, and for code that you do not trust, draw from [plan files](https://gocasso.mintlify.site/guide/inputs/plan-file).

## What you can do with it

### Draw from whatever you have

A folder of Terraform or OpenTofu code, a Terragrunt project, a Git URL with a subfolder and a tag, plan files that your pipeline already makes, or a small JSON file that you or an assistant write by hand. [Draw from your source](https://gocasso.mintlify.site/guide/inputs) has a page for each.

```sh
gocasso draw --source 'https://github.com/org/repo//environments/prod?ref=v1.2' --mockcreds
gocasso draw --source infra --planfile plan.json --graphfile graph.dot    # no credentials at all
```

### See what a change does before it is applied

Put the plan on the picture: what is created, changed, replaced or destroyed, where the deployed state has drifted, what each part costs with Infracost, and what Checkov or Trivy found. As a picture for a pull request, or as one interactive HTML page that hides the secrets it recognises.

| What the plan changes | The same, as a page |
|---|---|
| <img src="docs/img/marks-changes.png" alt="A diagram with signs for created, changed and destroyed resources" width="420"> | `gocasso html --source infra --changes --state state.json --drift --cost costs.json --findings findings.sarif` |

[Plan changes](https://gocasso.mintlify.site/guide/overlays/plan-changes), [drift](https://gocasso.mintlify.site/guide/overlays/drift), [costs](https://gocasso.mintlify.site/guide/overlays/costs), [security findings](https://gocasso.mintlify.site/guide/overlays/security), [the interactive page](https://gocasso.mintlify.site/guide/output/html).

### Keep editing in draw.io, and keep your edits

Export to draw.io, move things, restyle them, add notes. When the code changes, `--update` brings the file up to date and keeps what you did by hand.

```sh
gocasso draw --source infra --format drawio --outfile architecture.drawio
gocasso draw --source infra --update architecture.drawio
```

[The draw.io workflow](https://gocasso.mintlify.site/workflows/drawio), from the first export to a diagram that a team keeps in its repository.

### Let an AI assistant draw

`gocasso mcp` is an MCP server with seven tools: an assistant can draw your Terraform, or design an architecture in the chat and have it drawn with the real icons, with the picture shown in the conversation where the client supports it.

```sh
claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
```

gocasso can also ask a language model, a local one with Ollama if you like, for labels and numbered flows. A suggestion can add words to the diagram and never changes what is in it. [AI assistants](https://gocasso.mintlify.site/workflows/ai) covers the set-up for each client, the tools, and exactly [what is sent](https://gocasso.mintlify.site/workflows/ai/privacy).

### Put it in the pipeline

A diagram on every pull request, or one in the repository that is never out of date. There are GitHub actions, pre-commit hooks and recipes for GitLab, Azure Pipelines, Jenkins and CircleCI, and with `SOURCE_DATE_EPOCH` set the same source gives the same file, byte for byte. [CI/CD](https://gocasso.mintlify.site/workflows/ci) starts with which pattern fits your pipeline.

### Ask why

Every box and arrow has a reason, and gocasso can say it:

```console
$ gocasso explain 'aws_lambda_function.api -> aws_sqs_queue.shipments' --source live
aws_lambda_function.api -> aws_sqs_queue.shipments
  Status: in the graph: an arrow
  ...
```

[`explain`](https://gocasso.mintlify.site/guide/shape/explain) also says what became of a resource that is not in the picture.

### And the rest

- **Several root modules as one diagram**: Terragrunt units or separate states, joined where one uses the outputs of another. [Stacks](https://gocasso.mintlify.site/guide/inputs/stacks)
- **Your words on the diagram**: titles, labels, actors and numbered flows from a small [annotation file](https://gocasso.mintlify.site/guide/shape/annotations)
- **As much detail as the reader needs**: everything, the [standard view](https://gocasso.mintlify.site/guide/shape/detail), or services only, for diagrams of hundreds of resources
- **Nine formats**: PNG, SVG, PDF, JPEG, GIF, BMP, TIFF, draw.io and HTML, from [one command](https://gocasso.mintlify.site/guide/output/pictures)
- **Safe by design**: your folder is planned in a private copy, secrets are [hidden](https://gocasso.mintlify.site/guide/overlays/secrets) in pages and prompts, and inputs have limits

## Learn more

| | |
|---|---|
| [Your first diagram](https://gocasso.mintlify.site/guide/start/first-diagram) | From nothing to a picture of your own code |
| [Examples](examples/README.md) | Sixteen small projects with their commands and pictures: three clouds, plan files, overlays, draw.io, Terragrunt, stacks |
| [Tutorials](https://gocasso.mintlify.site/tutorials/first-diagram) | Step by step: annotations, pull-request comments, reviewing changes, draw.io, assistants |
| [Documentation](https://gocasso.mintlify.site) | Guides for every input, option and output, and the [command reference](https://gocasso.mintlify.site/reference/cli/gocasso) |
| [Questions](https://gocasso.mintlify.site/guide/help/faq) and [troubleshooting](https://gocasso.mintlify.site/guide/help/troubleshooting) | When something does not work |
| [Coming from TerraVision](https://gocasso.mintlify.site/guide/help/terravision) | The same flags and files work; what is different |

For work on gocasso itself: the [register of corrections](DEVIATIONS.md) and the [project notes](project/README.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities as described in [SECURITY.md](SECURITY.md).

## Licence

[AGPL-3.0-only](LICENSE). Attribution is in [CREDITS.md](CREDITS.md); other parties' material, such as the vendors' icons, has terms of its own, in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
