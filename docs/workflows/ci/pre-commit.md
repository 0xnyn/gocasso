---
title: "pre-commit"
description: "Hooks that draw the diagram again before a commit."
---

Use this to stop an out-of-date diagram at the commit, with [pre-commit](https://pre-commit.com). The hooks draw the diagram again when the files it is made from change, and fail if the committed one was different. Add the new file and commit again. A further hook checks graph and annotation files.

<Note>

gocasso has no release yet. Until then only the hooks `gocasso` and `gocasso-validate`, with a program you built yourself, and `gocasso-golang` can work, and a copy of the hook in your own configuration, as [example 12](https://github.com/0xnyn/gocasso/tree/main/examples/12-ci-github-actions) does.

</Note>

## The hook

[//]: # (from: integrations/pre-commit/README.md)

```yaml
repos:
  - repo: https://github.com/0xnyn/gocasso
    rev: v0.1.0-alpha.1
    hooks:
      - id: gocasso
        args: [--source, infra, --outfile, docs/architecture.svg, --format, svg]
        files: ^infra/
      - id: gocasso-validate
```

| Hook | Runs | Needs |
|---|---|---|
| `gocasso` | The `gocasso` on `PATH` | gocasso |
| `gocasso-golang` | A gocasso that pre-commit builds from source, once for each `rev` | Go; the first run takes minutes |
| `gocasso-docker` | The slim image | Docker |
| `gocasso-validate` | `gocasso validate`, on each graph and annotation file that changed | gocasso on `PATH` |

For the first three, `args` are those of `gocasso draw`. The default is `--source . --outfile architecture.svg --format svg`. Give `--outfile` an extension, as without one the provider is added to the name.

With `drawio` among the formats, a `.drawio` file that is there is brought up to date as with `--update`, so what people edited in it stays. Add `--update-existing=false` to `args` to draw it from scratch. After an edit in draw.io the first run rewrites the file once, to record the edit.

## A hook of your own, which works today

This runs the gocasso on your `PATH`, with plan files:

[//]: # (from: examples/12-ci-github-actions/pre-commit-config.yaml)

```yaml
# Copy to .pre-commit-config.yaml at the top of your repository.
# This runs the gocasso on your PATH, so it works with one that you built.
repos:
  - repo: local
    hooks:
      - id: gocasso
        name: gocasso diagram
        language: system
        entry: env SOURCE_DATE_EPOCH=0 gocasso draw
        args:
          - --source=infra
          - --planfile=infra/plan.json
          - --graphfile=infra/graph.dot
          - --format=svg
          - --outfile=docs/architecture.svg
        files: ^infra/
        pass_filenames: false
```

It does not notice a diagram that was never added to the repository, so add the first one by hand; the published `gocasso` hook reports that too.

## Check graph and annotation files

The hook `gocasso-validate` runs `gocasso validate` on each `*.tvg.json`, `*.annotations.yml`, `gocasso.yml` and `terravision.yml` that changed, also with the ending `.yaml`, and fails if a file has errors. `NAME.annotations.yml` is checked against `NAME.tvg.json` if that is there. For annotation files with other names, set `files`; to check them against a graph file, give `args: [--graph=architecture.tvg.json]`.

To try the check without pre-commit, on the files of the examples:

```sh
gocasso validate examples/01-quickstart-graph-file/photos.tvg.json
```

[//]: # (output)

```text
OK: 18 nodes, 24 edges
```

## What the hooks watch

Without your own `files`, the three drawing hooks run when one of these changes: a `.tf`, `.tofu`, `.tfvars` or `.hcl` file (also with `.json`, which covers `.tf.json` and `terragrunt.hcl`), a `.tvg.json`, `plan.json`, `graph.dot`, `tfdata.json`, `gocasso.yml`, `terravision.yml`, `stack.yml` or `*.annotations.yml`, the YAML ones also as `.yaml`. If your annotation file has another name, set `files`.

## Speed

- **Draw from files.** A Terraform folder is planned in the hook, which takes as long as `terraform plan` and needs an engine and credentials or `--mockcreds`. Plan files or a `.tvg.json` are drawn without either. Plans can contain secrets, so think before you commit one.
- **Narrow `files`** to your folder, so other commits skip the hook.
- **Use `gocasso`** if it is installed. `gocasso-golang` builds once per `rev`.
- `SKIP=gocasso git commit` leaves it out once.

## Other things to know

- The `gocasso-docker` image has no engine, so it needs plan files or a `.tvg.json`. For Terraform folders set `entry: -e SOURCE_DATE_EPOCH=0 ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform draw --update-existing`.
- The hooks set `SOURCE_DATE_EPOCH=0`, so the footer says 1970. Without a fixed time each run would make another file.
- Another version of gocasso can draw another picture. Use the same one everywhere; `rev` does that for the second and third hook.
- In CI run `pre-commit run --all-files`.

## Next

- [Keep a diagram in the repository](./keep-current.md)
- [A team workflow for draw.io](../drawio/team.md)
- [Annotations](../../guide/shape/annotations.md)
