---
title: "Diagrams in CI"
sidebarTitle: "Choose a pattern"
description: "Three ways to draw in a pipeline, and which to use."
---

Use these pages to keep a diagram current, or to show what a pull request changes. The job that draws from plan files needs neither Terraform nor credentials.

<Note>

gocasso has no release yet. The actions, images and versions on this page exist from the first one on. Until then the recipes are tested with a program built from the source.

</Note>

## Which pattern

| | Plan in the job with `--mockcreds` | Plan files made elsewhere | A graph file in the repository |
|---|---|---|---|
| Cloud credentials | No | Only where the plan is made, not where gocasso runs | No |
| Terraform or OpenTofu in the drawing job | Yes | No | No |
| Shows what a plan changes (`--changes`) | No, everything is "create" | Yes, if the plan was made with your state | No |
| Speed | As long as `init` and `plan` take | Drawing only | Drawing only |
| Drawing runs code from the pull request | Yes, the providers | No | No |
| Fits | AWS, Google Cloud or Azure code without lookups of existing resources | Pipelines that plan already, and code you do not trust | Diagrams that you edit by hand, or that are not made from code |

## Two ways to draw

**From a plan.** One job plans with your credentials and writes two files; another draws from them with neither Terraform nor credentials. Prefer this if you have a plan anyway, and for code you do not trust.

```sh
cd infra
terraform init -input=false
terraform plan -input=false -lock=false -out=tfplan
terraform show -json tfplan >plan.json
terraform graph >graph.dot
cd ..
gocasso draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot \
  --format svg,png --outfile architecture.svg
```

All three of `--source`, `--planfile` and `--graphfile` are needed. `plan.json` is the output of `terraform show -json`, not of `terraform plan -json`. It can contain secrets in clear: let the artifact expire soon and do not make it public.

**From the folder.** gocasso runs `init` and `plan` itself, in a private copy. It never applies.

```sh
gocasso draw --source infra --mockcreds --format svg,png --outfile architecture.svg
```

`--mockcreds` plans AWS, Google Cloud and Azure code without credentials, unless it looks up existing resources or uses the providers `azuread` or `azapi`. See [Without cloud credentials](../../guide/inputs/mockcreds.md). [Example 12](../../examples/12-ci-github-actions.md) has a whole pipeline to try.

## Draw a graph file kept in the repository

A [graph file](../../guide/inputs/graph-file.md) (`.tvg.json`) is drawn with no Terraform, no credentials and no network. You write it by hand, or make it once with `gocasso graph` and commit it. It changes only when somebody changes it, so it does not follow your code by itself.

```sh
gocasso validate architecture.tvg.json
gocasso draw --source architecture.tvg.json --format svg --outfile architecture.svg
```

## Your CI system

| You use | Take |
|---|---|
| GitHub | The [diagram action](https://github.com/0xnyn/gocasso/tree/main/integrations/github-action): before and after in a comment on the pull request |
| GitHub, with your own steps | The [setup action](https://github.com/0xnyn/gocasso/tree/main/integrations/setup-action) |
| GitLab, Jenkins, CircleCI, Azure Pipelines, Bitbucket | A [recipe](https://github.com/0xnyn/gocasso/tree/main/integrations/ci) with the container image |
| pre-commit | The [hooks](https://github.com/0xnyn/gocasso/tree/main/integrations/pre-commit) |

<CardGroup cols={2}>
  <Card title="GitHub Actions" href="./github-actions">
    The diagram action and the setup action
  </Card>
  <Card title="Comment on a pull request" href="./pull-request">
    Before, after and what the plan changes
  </Card>
  <Card title="Keep a diagram current" href="./keep-current">
    Commit it, or fail when it is out of date
  </Card>
  <Card title="GitLab CI" href="./gitlab">
    A recipe with artifacts
  </Card>
  <Card title="Azure Pipelines" href="./azure">
    A recipe with docker run
  </Card>
  <Card title="Jenkins" href="./jenkins">
    A declarative pipeline
  </Card>
  <Card title="CircleCI" href="./circleci">
    A workflow with a workspace
  </Card>
  <Card title="pre-commit" href="./pre-commit">
    Before the commit leaves your machine
  </Card>
  <Card title="Exit codes and limits" href="./limits">
    What a failing step means
  </Card>
  <Card title="Install in runners" href="./runners">
    Versions, images and verification
  </Card>
  <Card title="Tutorial" href="../../tutorials/from-terraform-to-pr-comment">
    From Terraform to a comment on a pull request
  </Card>
</CardGroup>
