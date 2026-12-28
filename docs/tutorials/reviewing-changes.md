---
title: "Review a change"
description: "Put a plan, the state, costs and findings on one diagram."
---

A plan of 300 lines says what will change, and hides it well. In this tutorial you put a plan, the state, the costs and the findings of a scanner on one diagram.

**You need** gocasso and the gocasso repository. The files of [example 08](https://github.com/0xnyn/gocasso/tree/main/examples/08-interactive-html-overlays) are made up, so no account and no scanner are needed. Work in the top folder of the repository and save the first part of the command, which stays the same, as `review.sh`:

[//]: # (file: review.sh)

```sh
example=examples/08-interactive-html-overlays
command=$1
shift
gocasso "$command" --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot "$@"
```

## 1. What changes

```sh
sh review.sh draw --changes --outfile changes.png
```

[//]: # (output)

```text
...
Note: the plan: 1 to create, 1 to update, 1 to replace, 2 to delete, 7 unchanged
Note: changes to resources that are not in the diagram: aws_s3_bucket.archive (delete)
Wrote changes.png
```

| Sign | Means |
|---|---|
| `+` | Created |
| `~` | Updated in place, or several resources in one icon that change differently |
| `±` | Replaced: deleted and made anew. **Look at these first** |
| `-` | Deleted |

Read the notes too. A bucket is deleted that is no longer in the code, so it has no place in the picture.

**The plan has to know your state.** Make it with `terraform plan` in your real workspace and save it as in [the last tutorial](./from-terraform-to-pr-comment.md#1-plan-where-the-credentials-are). When gocasso plans by itself, it sees no state, and all is "create".

## 2. Why the cache is replaced

A picture has no room for reasons. The page has:

```sh
sh review.sh html --changes --outfile review.html
```

Open `review.html` in a browser and click the cache. The tab **Changes** has every value before and after, here `at_rest_encryption_enabled`, from `false` to `true`.

## 3. What was changed by hand

Save the state, with `terraform state pull > state.json`. The example has one:

```sh
sh review.sh html --changes --state examples/08-interactive-html-overlays/state.json --drift \
  --outfile review.html
```

[//]: # (output)

```text
...
Note: compared with the state: 7 in sync, 2 differ, 2 only in the state, 1 only in the configuration, 0 changed outside Terraform
Wrote review.html
```

`--drift` compares the state with what the code asks for. So it shows what somebody changed by hand and was saved in the state, but also what this plan is about to change. If a resource differs and you did not touch it in this change, ask why.

## 4. What it costs

[Infracost](https://www.infracost.io) writes a file with prices, by `infracost breakdown --path plan.json --format json --out-file costs.json`. The prices in the example are invented:

```sh
sh review.sh draw --cost examples/08-interactive-html-overlays/costs.json --outfile costs.png
```

[//]: # (output)

```text
...
Note: costs: 173.70 USD a month, 5 resources
...
```

Each box has the sum of what is in it. `?` means that there is no price, often because it depends on use.

## 5. What a scanner found

```sh
sh review.sh html --findings examples/08-interactive-html-overlays/findings.sarif --outfile review.html
```

[//]: # (output)

```text
...
Note: example-scanner: 4 findings on 4 resources (1 critical, 2 high, 1 medium)
Wrote review.html
```

With Checkov or Trivy installed, `--security auto` runs it for you. We have not run that here.

## 6. All of it, on one page

```sh
example=examples/08-interactive-html-overlays
sh review.sh html --title "Reports: next release" --changes \
  --state $example/state.json --drift --cost $example/costs.json \
  --findings $example/findings.sarif --outfile review.html
```

You have made `review.html`, one file that works without a network. The buttons at the top choose what the signs show.

Before you send it to anybody, look at it. Passwords and tokens are hidden [as far as they can be recognised](../guide/overlays/secrets.md); addresses, names and ARNs are not hidden.
