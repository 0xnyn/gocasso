---
title: "CircleCI"
description: "A CircleCI workflow that draws in the gocasso container."
---

Use this on CircleCI with the Docker executor.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

Both configurations come from the [recipe](https://github.com/0xnyn/gocasso/blob/main/integrations/ci/circleci.yml). Copy one into `.circleci/config.yml`.

## The smallest job

gocasso plans by itself, in a copy of the folder, with `--mockcreds`.

[//]: # (from: integrations/ci/circleci.yml)

```yaml
version: 2.1

executors:
  gocasso:
    docker:
      - image: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform
    shell: /bin/sh -eo pipefail # the image has no bash

jobs:
  diagram-from-source:
    executor: gocasso
    steps:
      - checkout
      - run:
          name: Draw
          # --mockcreds is for AWS and Google Cloud code, and needs no credentials.
          command: |
            gocasso draw --source infra --mockcreds --format svg,png --outfile architecture.svg
      - store_artifacts:
          path: architecture.svg
      - store_artifacts:
          path: architecture.png

workflows:
  diagram-from-source:
    jobs:
      - diagram-from-source
```

The image has no bash, so the executor sets `shell: /bin/sh -eo pipefail`.

## With a plan file

One job plans with your credentials, the other draws without. The two files go through a workspace.

[//]: # (from: integrations/ci/circleci.yml)

```yaml
version: 2.1

executors:
  gocasso:
    docker:
      - image: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform
    shell: /bin/sh -eo pipefail # the image has no bash

jobs:
  plan:
    executor: gocasso
    steps:
      - checkout
      - run:
          name: Plan
          working_directory: infra
          command: |
            terraform init -input=false
            terraform plan -input=false -lock=false -out=tfplan
            terraform show -json tfplan >plan.json
            terraform graph >graph.dot
      # A plan can contain secrets. Workspaces are not public, but are kept for
      # 15 days unless you set another time in the project.
      - persist_to_workspace:
          root: .
          paths: [infra/plan.json, infra/graph.dot]
  diagram:
    executor: gocasso
    steps:
      - checkout
      - attach_workspace:
          at: .
      - run:
          name: Draw
          command: |
            gocasso draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot --format svg,png --outfile architecture.svg
      - store_artifacts:
          path: architecture.svg
      - store_artifacts:
          path: architecture.png

workflows:
  diagram:
    jobs:
      - plan
      - diagram:
          requires: [plan]
```

Give the `plan` job your credentials, for instance with a context. A plan can contain secrets: workspaces are not public, but are kept for 15 days unless you set another time in the project.

## Where the picture goes

`store_artifacts` keeps the two files, and you find them on the Artifacts tab of the job. The recipe does not comment on pull requests.

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [Install in runners and containers](./runners.md)
