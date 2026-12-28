---
title: "Keep a diagram in the repository up to date"
sidebarTitle: "Keep a diagram current"
description: "Draw again on merge, commit the result, or fail the build when it is stale."
---

Use this when the diagram is a file beside your code, in a README or a wiki, and must not fall behind.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

## The same file from the same code

The footer has the time of drawing. Set `SOURCE_DATE_EPOCH`, in seconds since 1970, and the same input gives the same file every time, so that a commit or a comparison shows only real changes. From the top folder of the repository:

```sh
export SOURCE_DATE_EPOCH=0
folder=$(mktemp -d)
for name in one two; do
  gocasso draw --source examples/05-plan-file-ci/infra \
    --planfile examples/05-plan-file-ci/infra/plan.json \
    --graphfile examples/05-plan-file-ci/infra/graph.dot \
    --outfile "$folder/$name.svg"
done
cmp "$folder/one.svg" "$folder/two.svg" && echo "the same"
```

[//]: # (output)

```text
...
the same
```

Also keep these the same between runs: the `--source` text, which the footer shows; the version of gocasso, which it shows too; and the engine and provider versions, if gocasso plans. A label in a script that the built-in font lacks is drawn with a font of the machine, so such a picture can differ between machines.

## Which files are written

| Command | Files |
|---|---|
| `--outfile architecture.svg --format svg,png` | `architecture.svg`, `architecture.png` |
| `--outfile architecture --format svg,png`, from Terraform or a plan | `architecture-aws.svg`, `architecture-aws.png` |
| The same, from a `.tvg.json` | `architecture.svg`, `architecture.png` |

Without an extension the provider is added, so **give `--outfile` an extension** where a later step expects a certain name. The folder must exist. The name is relative to the current folder, not to `--source`.

The footer has the time. If you commit diagrams, set `SOURCE_DATE_EPOCH` to a fixed number, or each run makes a different file.

## Commit it from the pull request

The action draws and commits to the branch of the pull request. It sets `SOURCE_DATE_EPOCH` to `0` then, so only a change of the diagram makes a commit. A committed `.drawio` file is [brought up to date](#a-draw-io-file-that-people-edit), not replaced.

[//]: # (from: integrations/github-action/examples/commit.yml)

```yaml
# Keeps docs/architecture.svg and .drawio current: commits them to the branch of
# the pull request. A .drawio file that is there is brought up to date, and what
# people edited in it stays. The commit starts no new run, because it is made with
# the default token.
name: Commit the architecture diagram

on:
  pull_request:
    paths: ["infra/**"]

permissions:
  contents: write # commits to the branch of the pull request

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
          outfile: docs/architecture
          format: svg,drawio
          commit: "true"
          comment: "false"
          compare: "false" # nothing here shows before and after; saves a plan of the base
```

The commit starts no new workflow run, because it is made with the default token. The job draws the merge of the pull request with its base, which is what GitHub checks out. For a pull request from a fork nothing is committed.

## Regenerate on merge

The action also commits when a run is for a branch that was pushed. To draw after a merge, use the workflow above with this trigger in place of the `on` block:

[//]: # (from: integrations/github-action/examples/commit.yml, trigger changed to push)

```yaml
on:
  push:
    branches: [main]
    paths: ["infra/**"]
```

A ruleset or branch protection that refuses a direct commit makes the job fail, saying that it needs `contents: write` and a branch that allows it. The action does not open a pull request. Commit from the pull request instead, or fail the build as below.

## Fail the build when the diagram is stale

Draw into the committed file and ask Git whether anything differs. A new file that was never added must count too:

```sh
export SOURCE_DATE_EPOCH=0
folder=$(mktemp -d)
cp examples/05-plan-file-ci/infra/* "$folder"
cd "$folder"
git init -q
draw() {
  gocasso draw --source . --planfile plan.json --graphfile graph.dot \
    --format svg --outfile architecture.svg
}
draw
git add . && git -c user.name=ci -c user.email=ci@example.invalid commit -qm diagram
draw
git add --intent-to-add architecture.svg
git diff --exit-code --stat -- architecture.svg && echo "the diagram is current"
```

[//]: # (output)

```text
...
the diagram is current
```

`git diff --exit-code` ends with 1 when the file changed, which fails the job. For a graph file in the repository, the same as a workflow:

[//]: # (from: integrations/setup-action/README.md, the checkout pin of integrations/github-action/examples)

```yaml
name: Check the architecture diagram

on: pull_request

permissions:
  contents: read

jobs:
  diagram:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      # Replace main by the commit of a release.
      - uses: 0xnyn/gocasso/integrations/setup-action@main
        with:
          version: 0.1.0-alpha.1
      - env:
          SOURCE_DATE_EPOCH: "0"
        run: |
          gocasso draw --source architecture.tvg.json --format svg --outfile docs/architecture.svg
          git add --intent-to-add docs/architecture.svg
          git diff --exit-code --stat -- docs/architecture.svg
```

A [pre-commit hook](./pre-commit.md) does the same before the commit is pushed.

## A draw.io file that people edit

`--update` brings a `.drawio` file that gocasso wrote up to date and keeps what you moved, restyled, relabelled or added. Give no `--outfile`, and the file itself is replaced. `--update-existing` does the same when the file that `--outfile` names is there already, and draws it for the first time otherwise, so one command serves both:

```sh
folder=$(mktemp -d)
example=examples/05-plan-file-ci/infra
gocasso draw --source $example --planfile $example/plan.json --graphfile $example/graph.dot \
  --update-existing --outfile "$folder/architecture.drawio"
gocasso draw --source $example --planfile $example/plan.json --graphfile $example/graph.dot \
  --update "$folder/architecture.drawio"
```

[//]: # (output)

```text
...
```

The GitHub action and the [pre-commit hooks](./pre-commit.md) do this by themselves: a `.drawio` file that is there is brought up to date, and what people edited in it stays. To draw it from scratch, set the input `overwrite-drawio: "true"` of the action, or add `--update-existing=false` to the arguments of a hook. A file that gocasso did not write, or the diagram of another project, makes the job fail. See [A team workflow](../drawio/team.md) and [Edit and re-export](../drawio/editing.md).

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [pre-commit](./pre-commit.md)
