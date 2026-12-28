---
title: "GitHub Actions"
description: "The diagram action and the setup action, with their inputs, outputs and permissions."
---

Use this on GitHub. The diagram action draws your code or a plan, uploads the diagram, and shows before and after in a comment on the pull request. The setup action only installs gocasso, for steps of your own.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

## The smallest workflow

It plans with `--mockcreds`, so it needs no cloud login. Save it under `.github/workflows/`.

[//]: # (from: integrations/github-action/examples/pull-request.yml)

```yaml
# Shows the diagram before and after on each pull request that changes
# Terraform code. gocasso runs terraform plan itself, in a copy of the folder.
name: Architecture diagram

on:
  pull_request:
    paths: ["infra/**"]

permissions:
  contents: write # commits the pictures to the branch gocasso-diagrams
  pull-requests: write # comments

concurrency:
  group: diagram-${{ github.ref }}
  cancel-in-progress: true

jobs:
  diagram:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: hashicorp/setup-terraform@dfe3c3f87815947d99a8997f908cb6525fc44e9e # v4.0.1
        with:
          terraform_wrapper: false
      # Replace main by the commit of a release.
      - uses: 0xnyn/gocasso/integrations/github-action@main
        with:
          version: 0.1.0-alpha.1
          source: infra
          format: svg,drawio
          # AWS and Google Cloud code is planned without credentials.
          extra-args: |
            --mockcreds
```

The action runs `gocasso draw`, and gocasso runs `terraform` itself, so the job installs Terraform first. `terraform_wrapper: false` keeps the output of `terraform` as it is. Change `infra` to your folder, and replace `@main` with the commit of a release.

![The diagram of the base branch](../../img/ci/before.png)

![The diagram of the pull request](../../img/ci/after.png)

The pictures are the before and after of [example 12](https://github.com/0xnyn/gocasso/tree/main/examples/12-ci-github-actions), drawn by the script of the action on a local machine.

## From a plan file

One job plans with your credentials, once for the pull request and once for its base. The second job has no cloud login and no Terraform. Use it if your code needs real credentials, and for `--changes`.

[//]: # (from: integrations/github-action/examples/plan-file.yml)

```yaml
# Two jobs: the first plans with credentials, the second draws from the plan
# files and has neither credentials nor Terraform.
name: Architecture diagram from a plan

on:
  pull_request:
    paths: ["infra/**"]

permissions:
  contents: read

jobs:
  plan:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write # signs in to the cloud
    strategy:
      matrix:
        include:
          - { name: head, ref: "" }
          - { name: base, ref: "${{ github.event.pull_request.base.sha }}" }
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          ref: ${{ matrix.ref }}
          persist-credentials: false
      - uses: hashicorp/setup-terraform@dfe3c3f87815947d99a8997f908cb6525fc44e9e # v4.0.1
        with:
          terraform_wrapper: false
      # Sign in to your cloud here.
      - working-directory: infra
        run: |
          terraform init -input=false
          terraform plan -input=false -lock=false -out=tfplan
          terraform show -json tfplan >plan.json
          terraform graph >graph.dot
      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2
        with:
          # A plan can contain secrets: keep it for as short as possible.
          name: plan-${{ matrix.name }}
          path: |
            infra/plan.json
            infra/graph.dot
          retention-days: 1

  diagram:
    needs: plan
    runs-on: ubuntu-latest
    permissions:
      contents: write # commits the pictures to the branch gocasso-diagrams
      pull-requests: write # comments
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333 # v8.0.2
        with:
          pattern: plan-*
          path: plans
      # Replace main by the commit of a release.
      - uses: 0xnyn/gocasso/integrations/github-action@main
        with:
          version: 0.1.0-alpha.1
          source: infra
          planfile: plans/plan-head/plan.json
          graphfile: plans/plan-head/graph.dot
          base-planfile: plans/plan-base/plan.json
          base-graphfile: plans/plan-base/graph.dot
```

Add the sign-in step of your cloud where the comment says. A plan can contain secrets, so the artifact is kept for one day.

## Inputs

| Input | Default | What it does |
|---|---|---|
| `version` | | The version to install. Required unless `gocasso` is set |
| `gocasso` | | Path of a gocasso that is installed already; nothing is downloaded |
| `verify` | `auto` | How the download is checked: `auto`, `signature` or `checksum` |
| `source` | `.` | Terraform folder or graph file (`.tvg.json`) |
| `planfile`, `graphfile` | | Plan and graph as files. Then neither Terraform nor credentials are needed |
| `base-planfile`, `base-graphfile` | | The same for the base branch, for the picture of before |
| `varfile` | | `.tfvars` files, one per line |
| `annotate` | | Annotation file |
| `outfile` | `architecture` | Name without extension, inside the repository. The files are `<outfile>.<format>` |
| `format` | `svg` | Such as `svg,png,drawio`. `both` is `png,svg` |
| `overwrite-drawio` | `false` | Draw an existing `.drawio` file from scratch, and lose what was edited in it. By default it is brought up to date and the edits stay, see [keeping a diagram current](./keep-current.md#a-draw-io-file-that-people-edit) |
| `extra-args` | | More arguments of `gocasso draw`, one per line |
| `source-date-epoch` | commit time | Time in the footer; `0` with `commit` |
| `compare` | `true` | On pull requests, draw the base too |
| `upload`, `artifact-name` | `true`, `architecture-diagram` | Upload the diagrams as an artifact |
| `comment` | `true` | One comment per `artifact-name`, updated by later runs |
| `images`, `images-branch` | `branch`, `gocasso-diagrams` | How the comment shows pictures, see [comments](./pull-request.md) |
| `commit`, `commit-message` | `false`, `docs: update architecture diagram` | Commit the diagrams to the branch |
| `token` | `github.token` | Token for comments and commits |

| Output | Value |
|---|---|
| `files` | The diagrams, one path per line |
| `changed` | `true` or `false`; empty if there is nothing to compare with |
| `artifact-url` | Where the artifact can be downloaded |
| `comment-url` | The comment on the pull request |
| `commit` | The commit with the diagrams, if one was made |

## Cache, artifact and job summary

- **Cache.** The action keeps the downloaded gocasso archive in the cache of GitHub Actions and checks it again each time. It does not cache Terraform providers; set `TF_PLUGIN_CACHE_DIR` and cache that folder yourself if `init` is slow.
- **Artifact.** The diagrams, `after.png` and, if there is one, `before.png` are uploaded under `artifact-name`.
- **Job summary.** When the action comments on a pull request it writes the same text to the summary of the job.

## Your own steps

The [setup action](https://github.com/0xnyn/gocasso/tree/main/integrations/setup-action) installs a release on Linux, macOS and Windows, and adds it to `PATH`. It needs no permissions and no token.

[//]: # (from: integrations/setup-action/README.md)

```yaml
- uses: 0xnyn/gocasso/integrations/setup-action@<commit SHA>
  with:
    version: 0.1.0-alpha.1
- run: gocasso draw --source architecture.tvg.json --outfile architecture.svg
```

| Input | Default | What it does |
|---|---|---|
| `version` | required | A full version such as `0.1.0-alpha.1`. There is no `latest` |
| `verify` | `auto` | `auto`: checksum, and signature if cosign is installed. `signature`: fail without cosign. `checksum`: checksum only |
| `cache` | `true` | Keep the archive in the Actions cache |
| `download-base` | GitHub Releases | For a mirror |

Its outputs are `version` and `path`. To check the signature too, add `sigstore/cosign-installer` before this step.

## Permissions on GitHub

The action needs `contents: read` alone to upload a diagram, `pull-requests: write` to comment, and `contents: write` to show pictures in the comment or to commit the diagram. GitHub cannot show a file from an artifact in a comment, so by default the pictures are committed to a branch of their own, `gocasso-diagrams`; `images: link` avoids that. [Its README](https://github.com/0xnyn/gocasso/tree/main/integrations/github-action#pictures-in-comments) compares the two.

Pull requests from forks get no comment, as their token may only read. Do not use `pull_request_target` instead: a plan runs programs from the pull request.

## Next

- [Comment the diagram on a pull request](./pull-request.md)
- [Keep a diagram in the repository up to date](./keep-current.md)
- [Other CI systems](./index.md#your-ci-system)
