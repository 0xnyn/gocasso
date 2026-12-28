# gocasso diagram action

Draws a diagram from Terraform code or a plan, uploads it, and shows before and after in one comment on the pull request.

> gocasso has no release yet. This action works from the first one on.

```yaml
permissions:
  contents: write
  pull-requests: write
steps:
  - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
  - uses: hashicorp/setup-terraform@dfe3c3f87815947d99a8997f908cb6525fc44e9e # v4.0.1
    with:
      terraform_wrapper: false
  - uses: 0xnyn/gocasso/integrations/github-action@<commit SHA>
    with:
      version: 0.1.0-alpha.1
      source: infra
```

Complete workflows are in [examples](examples): [pull request](examples/pull-request.yml), [from a plan file](examples/plan-file.yml), [commit to the branch](examples/commit.yml).

## Inputs

| Input | Default | |
|---|---|---|
| `version` | | Version to install. Required unless `gocasso` is set |
| `gocasso` | | Path of a gocasso that is installed already |
| `verify` | `auto` | As in [setup-action](../setup-action/README.md) |
| `source` | `.` | Terraform folder or `.tvg.json` file |
| `planfile`, `graphfile` | | Plan and graph as files. Then neither Terraform nor credentials are needed |
| `base-planfile`, `base-graphfile` | | The same for the base branch |
| `varfile` | | `.tfvars` files, one per line |
| `annotate` | | Annotation file |
| `outfile` | `architecture` | Name without extension. The files are `<outfile>.<format>`, without a provider in the name |
| `format` | `svg` | Such as `svg,png,drawio`. `both` is `png,svg` |
| `overwrite-drawio` | `false` | Draw an existing `.drawio` file from scratch, and lose what was edited in it |
| `extra-args` | | More arguments of `gocasso draw`, one per line |
| `source-date-epoch` | commit time | Time in the footer; `0` with `commit` |
| `compare` | `true` | Draw the base too |
| `upload`, `artifact-name` | `true`, `architecture-diagram` | Artifact with the diagrams, `before.png` and `after.png` |
| `comment` | `true` | One comment per `artifact-name`, updated by later runs |
| `images`, `images-branch` | `branch`, `gocasso-diagrams` | See below |
| `commit`, `commit-message` | `false` | Commit the diagrams to the branch |
| `token` | `github.token` | |

Outputs: `files`, `changed`, `artifact-url`, `comment-url`, `commit`.

`source`, `planfile`, `graphfile`, `varfile`, `annotate`, `outfile`, `format` and `extra-args` are named as in TerraVision's action. Different: the default format is `svg`, `both` can be any list, and `extra-args` has one argument per line, so arguments with spaces work.

## draw.io files

If `format` has `drawio` and `<outfile>.drawio` is in the checkout, the action brings it up to date with `gocasso draw --update`: what people moved, relabelled or added stays, the title and other settings that the file remembers are used again, and a file that is current is not changed. The base is drawn with the `.drawio` file of the base, so that before and after can be compared. To update another file, or to use `--keep-removed`, give those arguments in `extra-args`.

A file that gocasso did not write, or the diagram of another project, makes the job fail. `overwrite-drawio: "true"` replaces the file in any case.

## Permissions

| Used | `contents` | `pull-requests` |
|---|---|---|
| Artifact only (`comment: "false"`) | `read` | |
| Comment with links (`images: link`) | `read` | `write` |
| Comment with pictures | `write` | `write` |
| `commit: "true"` | `write` | |

With a plan file no secrets are needed.

## Pictures in comments

GitHub cannot show a file from an artifact in a comment: it has to be downloaded as a zip.

| | `images: branch` (default) | `images: link` |
|---|---|---|
| Comment | Shows both pictures | Links to the artifact |
| Needs | `contents: write` | `contents: read` |
| Cost | A branch that grows by two pictures for each change | None |
| Lasts | Until the branch is deleted | As long as the artifact, 90 days by default |

The branch has no history in common with your code, and comments link to a commit, so older comments keep their pictures. In private repositories only people with access see them. Delete the branch at any time to free the space; the pictures of old comments then disappear. If the commit is refused, for instance by a ruleset, the comment falls back to a link.

## Before and after

The base is the first parent of the merge commit that GitHub checks out, so changes others merged in the meantime do not show up. If the checkout is something else, it is `pull_request.base.sha`. Its files are read in a separate worktree. With plan files give `base-planfile` too: a plan cannot be made from a commit without Terraform.

If both pictures are the same, there is no comment, or the existing one says so.

## Security

- **Forks.** The token of a pull request from a fork may only read, so there is no comment and no commit; the diagram is in the artifact. Do not switch to `pull_request_target` to get around this: planning runs providers and `external` programs from the pull request, there with a token that may write.
- **Plans can contain secrets.** This action uploads diagrams, not plans. The interactive `html` format can show attributes of resources; look at one before you publish it.
- Pin this action, like all others, to a commit.

## Tests

`test/run.sh PATH_OF_GOCASSO` runs the scripts of both actions with a release from a folder and a stand-in for GitHub's API.
