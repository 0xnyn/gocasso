# Diagrams in GitHub Actions and pre-commit

Before and after on every pull request, and a committed diagram that cannot get out of date.

| Before | After |
|---|---|
| ![The main branch](output/before.png) | ![The pull request](output/after.png) |

> **gocasso has no release yet.** The action cannot install it, so [pull-request.yml](pull-request.yml) does not work today. [local-build.yml](local-build.yml) builds gocasso from its source and does not depend on a release. Neither has run on GitHub; their syntax is checked with actionlint.

## Try it on your machine

[try-locally.sh](try-locally.sh) makes a repository with a pull request in a temporary folder, and runs on it the scripts that the action and the pre-commit hook consist of. It needs git and jq, and sends nothing anywhere:

<!-- needs: git, jq -->
```sh
examples/12-ci-github-actions/try-locally.sh examples/12-ci-github-actions/output
```

<!-- output -->
```text
== The diagram action
...
changed=true
== The pre-commit hook
Without a diagram in the repository:
gocasso: docs/architecture.svg was out of date and has been drawn again; add it with: git add docs/architecture.svg
With the current one:
it passes
```

The pictures above are what it drew. The main branch is in [base](base); the pull request, [example 05](../05-plan-file-ci/infra), adds a queue for what fails and a topic.

## The workflows

| File | Works | Does |
|---|---|---|
| [local-build.yml](local-build.yml) | With a copy of gocasso's source that the workflow can read; name it in the file | Draws the plan files in the repository and uploads the diagram |
| [pull-request.yml](pull-request.yml) | From the first release on | Plans in one job, draws in another that has no credentials, and comments with both pictures |

The [action's README](../../integrations/github-action/README.md) has all inputs, and what each needs to be permitted.

Do not change `pull_request` to `pull_request_target` to serve forks: a plan runs programs from the pull request, there with a token that may write.

## The pre-commit hook

Copy [pre-commit-config.yaml](pre-commit-config.yaml) to `.pre-commit-config.yaml`. It runs the gocasso on your PATH, so it works with your own build. When something in `infra/` changes, the diagram is drawn again, and the commit fails if it was out of date. Add the new file and commit again. pre-commit does not notice a diagram that is not in the repository yet, so add the first one by hand.
