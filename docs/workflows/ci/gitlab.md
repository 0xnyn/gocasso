---
title: "GitLab CI"
description: "Draw in GitLab CI with the container image, from the folder or from a plan."
---

Use this on GitLab. The job image is `-terraform`, which has gocasso, Terraform, Git and a shell. The slim image has no shell, and GitLab cannot run a job in it.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

Both blocks come from the [recipe](https://github.com/0xnyn/gocasso/blob/main/integrations/ci/gitlab-ci.yml). Copy one into `.gitlab-ci.yml`.

## The smallest job

gocasso plans by itself, in a copy of the folder, with `--mockcreds`.

[//]: # (from: integrations/ci/gitlab-ci.yml)

```yaml
variables:
  GOCASSO_IMAGE: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform

stages: [plan, diagram]

diagram-from-source:
  stage: diagram
  needs: []
  image:
    name: $GOCASSO_IMAGE
    entrypoint: [""]
  script:
    # --mockcreds is for AWS and Google Cloud code, and needs no credentials.
    - gocasso draw --source infra --mockcreds --format svg,png --outfile architecture.svg
  artifacts:
    paths: [architecture.svg, architecture.png]
```

`entrypoint: [""]` is needed: the image starts gocasso, and GitLab wants to start a shell.

## With a plan file

One job plans with your credentials, the other draws without.

[//]: # (from: integrations/ci/gitlab-ci.yml)

```yaml
variables:
  GOCASSO_IMAGE: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform

stages: [plan, diagram]

plan:
  stage: plan
  image:
    name: $GOCASSO_IMAGE
    entrypoint: [""]
  script:
    - cd infra
    - terraform init -input=false
    - terraform plan -input=false -lock=false -out=tfplan
    - terraform show -json tfplan >plan.json
    - terraform graph >graph.dot
  artifacts:
    # A plan can contain secrets: keep it for a short time, and not public.
    paths: [infra/plan.json, infra/graph.dot]
    expire_in: 1 hour
    access: developer

diagram:
  stage: diagram
  needs: [plan]
  image:
    name: $GOCASSO_IMAGE
    entrypoint: [""]
  script:
    - gocasso draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot --format svg,png --outfile architecture.svg
  artifacts:
    paths: [architecture.svg, architecture.png]
    expose_as: architecture diagram
```

Set your cloud credentials as CI/CD variables for the `plan` job. `plan.json` can contain secrets: the recipe keeps the artifact for an hour and lets only developers and above download it. Draw with OpenTofu by using the `-tofu` image and `tofu` in the commands.

## Where the picture goes

The `diagram` job keeps `architecture.svg` and `architecture.png` as artifacts, and `expose_as` puts a link to them on the merge request. The recipe does not post a comment on the merge request.

## Notes

- `needs: []` lets the job from the folder run without waiting for the stage before it.
- To run only when the code changes, add `rules` with `changes` for your folder.
- To fail on a stale committed diagram, use the [check of the diagram](./keep-current.md#fail-the-build-when-the-diagram-is-stale).
- A runner that uses the Kubernetes executor treats entry points differently.

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [Install in runners and containers](./runners.md)
