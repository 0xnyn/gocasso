---
title: "Azure Pipelines"
description: "Draw in Azure Pipelines with docker run."
---

Use this on Azure Pipelines. A `container:` job does not work with the gocasso images, as Azure needs bash, glibc and an image without an entry point there, so a step runs them with `docker`.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

Both blocks come from the [recipe](https://github.com/0xnyn/gocasso/blob/main/integrations/ci/azure-pipelines.yml).

## The smallest job

gocasso plans by itself in the `-terraform` image, with `--mockcreds`, so the agent needs no Terraform of its own.

[//]: # (from: integrations/ci/azure-pipelines.yml)

```yaml
trigger:
  branches:
    include: [main]
  paths:
    include: [infra]

pool:
  vmImage: ubuntu-latest

variables:
  gocassoImage: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1

jobs:
  - job: diagram_from_source
    steps:
      - script: |
          docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD:/work" $(gocassoImage)-terraform draw --source infra --mockcreds --format svg,png --outfile architecture.svg
        displayName: Draw
      - script: |
          mkdir -p "$(Build.ArtifactStagingDirectory)/diagram"
          cp architecture.svg architecture.png "$(Build.ArtifactStagingDirectory)/diagram"
        displayName: Collect
      - publish: $(Build.ArtifactStagingDirectory)/diagram
        artifact: architecture-diagram-from-source
```

`HOME=/tmp` gives the user of the agent, who has no home folder in the image, a place for Terraform's files.

## With a plan file

The plan step runs in the `-terraform` image, as Microsoft-hosted agents have no Terraform; the drawing step uses the slim image with `--network none`. Give the plan step what your providers read, such as `-e ARM_CLIENT_ID` and the other `ARM_*` variables on the `docker run` line, and name secret variables under `env:` of the step.

[//]: # (from: integrations/ci/azure-pipelines.yml)

```yaml
trigger:
  branches:
    include: [main]
  paths:
    include: [infra]

pool:
  vmImage: ubuntu-latest

variables:
  gocassoImage: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1

jobs:
  - job: diagram
    steps:
      # Give the container what your providers read, such as
      #   -e ARM_CLIENT_ID -e ARM_CLIENT_SECRET -e ARM_TENANT_ID -e ARM_SUBSCRIPTION_ID
      # and name secret variables under "env:" of this step.
      - script: |
          docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD:/work" -w /work/infra --entrypoint /bin/sh $(gocassoImage)-terraform -ec '
            terraform init -input=false
            terraform plan -input=false -lock=false -out=tfplan
            terraform show -json tfplan >plan.json
            terraform graph >graph.dot
          '
        displayName: Plan
      - script: |
          docker run --rm --network none --user "$(id -u):$(id -g)" -v "$PWD:/work" $(gocassoImage) draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot --format svg,png --outfile architecture.svg
        displayName: Draw
      - script: |
          mkdir -p "$(Build.ArtifactStagingDirectory)/diagram"
          cp architecture.svg architecture.png "$(Build.ArtifactStagingDirectory)/diagram"
        displayName: Collect
      - publish: $(Build.ArtifactStagingDirectory)/diagram
        artifact: architecture-diagram
```

## Where the picture goes

`publish` uploads the folder as a pipeline artifact, `architecture-diagram`. The `publish` keyword works on Azure DevOps Services; Azure DevOps Server needs the Publish Build Artifacts task. The recipe does not comment on pull requests.

## Notes

- The `trigger` block runs it for pushes to `main` that change `infra`. Pull request triggers depend on where the repository is, see the Azure documentation.
- `$(gocassoImage)-terraform` is the variable with a suffix, so one variable pins both images.
- `plan.json` can contain secrets and stays on the agent here: do not publish it.

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [Install in runners and containers](./runners.md)
