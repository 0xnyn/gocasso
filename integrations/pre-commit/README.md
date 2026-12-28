# pre-commit hooks

They check graph and annotation files, and keep a diagram in your repository current: when Terraform code, a plan or a graph file changes, the diagram is drawn again, and the commit fails if it was out of date. Add the new file and commit again.

> gocasso has no release yet. Until then only `gocasso` with a program you built yourself, and `gocasso-golang`, can work.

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
| `gocasso` | The `gocasso` on PATH | gocasso |
| `gocasso-golang` | A gocasso that pre-commit builds from source, once for each `rev` | Go; the first run takes minutes |
| `gocasso-docker` | `ghcr.io/0xnyn/gocasso`, the slim image | Docker |
| `gocasso-validate` | `gocasso validate`, on each graph and annotation file that changed | gocasso on PATH |

For the first three `args` are those of `gocasso draw`. The default is `--source . --outfile architecture.svg --format svg`.

- **Files that people edit in draw.io are safe.** With `drawio` among the formats, a `.drawio` file that is there is brought up to date as with `--update`. Add `--update-existing=false` to `args` to draw it from scratch. After an edit in draw.io the first run rewrites the file once, to record the edit.
- **Without your own `files`** the three run when Terraform, OpenTofu or Terragrunt code changes, variables, `*.tvg.json`, `plan.json`, `graph.dot`, `tfdata.json`, `gocasso.yml`, `terravision.yml`, `stack.yml` or `*.annotations.yml`. If your annotation file has another name, set `files`.
- **`gocasso-validate`** looks at `*.tvg.json`, `*.annotations.yml`, `gocasso.yml` and `terravision.yml`, also with the ending `.yaml`. `NAME.annotations.yml` is checked against `NAME.tvg.json` if that is there. For annotation files with other names set `files`, and `args: [--graph=architecture.tvg.json]` to check them against a graph file.
- **Give `--outfile` an extension.** Without one gocasso adds the provider, as in `architecture-aws.svg`.
- **Terraform folders are planned.** That takes as long as `terraform plan`, needs an engine, and credentials or `--mockcreds`. For a fast hook draw from files: `--source infra --planfile infra/plan.json --graphfile infra/graph.dot`, or a `.tvg.json`. Plans can contain secrets, so think before you commit one.
- **The slim image has no engine**, so `gocasso-docker` needs plan files or a `.tvg.json`. For Terraform folders set `entry: -e SOURCE_DATE_EPOCH=0 ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform draw --update-existing`.
- **A diagram that is not in the repository yet** is only reported by `gocasso`. The other two are judged by pre-commit itself, which does not look at new files. Add the diagram once by hand.
- The hooks set `SOURCE_DATE_EPOCH=0`, so the footer says 1970. Without a fixed time each run would make another file.
- Another version of gocasso can draw another picture. Use the same one everywhere; `rev` does that for the second and third hook.

In CI run `pre-commit run --all-files`.

`test.sh PATH_OF_GOCASSO` tests all four; the Go build and Docker are replaced by stand-ins.
