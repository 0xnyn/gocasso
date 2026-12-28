---
title: "From Terraform to a comment on a pull request"
sidebarTitle: "From Terraform to a pull request"
description: "Show the architecture before and after on each pull request, with no credentials in the drawing job."
---

**You need** a gocasso that you built and the gocasso repository; to try it without GitHub, also git and jq.

At the end, a pull request that changes Terraform code shows the architecture before and after. The job that draws has no cloud credentials.

<Note>

gocasso has no release yet, so the GitHub action cannot install it, and steps 3 and 4 cannot run on GitHub today. Steps 1 and 2 and the trial at the end work with a gocasso that you [built](../guide/start/install.md).

</Note>

The commands are for the top folder of the gocasso repository and use its [example 05](https://github.com/0xnyn/gocasso/tree/main/examples/05-plan-file-ci). Put your own folder in place of it.

## 1. Plan, where the credentials are

In the folder of your code:

[//]: # (skip: it needs an AWS account; the example has the files)

```sh
terraform init -input=false
terraform plan -input=false -lock=false -out=tfplan
terraform show -json tfplan > plan.json
terraform graph > graph.dot
```

You get two files: `plan.json`, with the resources, and `graph.dot`, with what depends on what.

**Treat `plan.json` as a secret.** It has passwords in clear, also those that Terraform marks as sensitive.

## 2. Draw, where they are not

```sh
gocasso draw --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot \
  --format svg,png --outfile architecture.svg
```

[//]: # (output)

```text
Using pre-generated plan and graph files. No Terraform commands will be executed.
Wrote architecture.svg
Wrote architecture.png
```

This step runs no Terraform, needs no network, and is safe for code that you do not trust. A plan is not: it runs the providers and programs that the code names.

Give `--outfile` an extension. Without one the file is called `architecture-aws.svg`, and a later step may look for another.

## 3. Put both into a workflow

[pull-request.yml](https://github.com/0xnyn/gocasso/blob/main/examples/12-ci-github-actions/pull-request.yml) has two jobs:

| Job | Has | Does |
|---|---|---|
| `plan`, once for the pull request and once for its base | Your cloud login | Step 1, and saves the two files as an artifact for one day |
| `diagram` | The right to comment, no cloud login | Step 2 for both, and a comment |

Copy it to `.github/workflows/`, add your cloud's login step, and change `infra` if your code is elsewhere.

## 4. Read the comment

The comment has a picture of before and one of after, and is updated with each push. If both are the same it says so, or there is none.

To show pictures the action commits them to a branch of their own, `gocasso-diagrams`, because GitHub cannot show a file from an artifact. If you do not want that, set `images: link`. [Diagrams in CI](../workflows/ci/github-actions.md#permissions-on-github) says which permission each needs.

Pull requests from forks get no comment, as their token may only read. Do not change the trigger to `pull_request_target`: that runs a stranger's code with a token that may write.

## Try it now, without GitHub

This makes a repository with a pull request in a temporary folder and runs the script of the action on it. It needs git and jq:

[//]: # (needs: git, jq)

```sh
mkdir -p pull-request
examples/12-ci-github-actions/try-locally.sh pull-request
```

You have made `pull-request/before.png` and `pull-request/after.png`, the two pictures of the comment.

## Next

- [Review what a plan changes](./reviewing-changes.md), on one diagram
- [Other systems than GitHub](../workflows/ci/index.md)
