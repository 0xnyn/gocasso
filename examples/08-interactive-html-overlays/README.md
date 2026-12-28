# An interactive page: changes, drift, costs, findings

A picture shows what there is. The page also shows what a plan **changes**, where the state **differs**, what it **costs** and what a scanner **found**, on the resource that each is about.

| Changes | Costs |
|---|---|
| ![A new queue, a changed server, a replaced cache, a deleted worker](output/changes.png) | ![Monthly costs on each resource and box](output/costs.png) |

Everything in this folder is made up, and the plan is a real one, made by Terraform from it:

| File | In real life from |
|---|---|
| [infra](infra), with `plan.json` and `graph.dot` | Your code, and [`terraform plan`](../05-plan-file-ci) with your state |
| [state.json](state.json) | `terraform state pull` |
| [costs.json](costs.json) | `infracost breakdown --format json`; the prices are invented |
| [findings.sarif](findings.sarif) | Checkov, Trivy or another scanner that writes SARIF |

## Make the page

```sh
gocasso html --source examples/08-interactive-html-overlays/infra \
  --planfile examples/08-interactive-html-overlays/infra/plan.json \
  --graphfile examples/08-interactive-html-overlays/infra/graph.dot \
  --title "Reports: next release" \
  --changes \
  --state examples/08-interactive-html-overlays/state.json --drift \
  --cost examples/08-interactive-html-overlays/costs.json \
  --findings examples/08-interactive-html-overlays/findings.sarif \
  --outfile examples/08-interactive-html-overlays/output/reports.html
```

<!-- output -->
```text
...
Note: the plan: 1 to create, 1 to update, 1 to replace, 2 to delete, 7 unchanged
Note: changes to resources that are not in the diagram: aws_s3_bucket.archive (delete)
...
Note: costs: 173.70 USD a month, 5 resources
...
Note: example-scanner: 4 findings on 4 resources (1 critical, 2 high, 1 medium)
...
```

Open [output/reports.html](output/reports.html) in a browser: download it first, as GitHub shows its source. It is one file that loads nothing from the network.

Click a resource, such as **EC2 Reports**, for its details:

| Tab | For EC2 Reports |
|---|---|
| Plan attributes | All attributes of the plan, secrets as `(sensitive)` |
| Enriched | The same as gocasso worked with them: references in place of IDs |
| Changes | `instance_type`: `t3.large` → `m6i.large`, and that the start-up script changes |
| Deployed | The values in the state |
| Drift | Where state and code differ, and which secrets were not compared |
| Cost | $78.11 a month, for 730 hours |
| Findings | One, high: the old metadata service is on |

The buttons at the top right, **Changes**, **Deployed**, **Drift**, **Cost** and **Findings (4)**, choose which signs the diagram shows, with a legend, and open a list. The list also has what is not in the diagram, such as the bucket that is deleted.

Drift compares the state with what the code asks for. So a change that you are about to make shows up there too, not only what somebody changed by hand.

## Signs on a picture

`draw` shows one of these at a time, as signs, in every format:

```sh
gocasso draw --source examples/08-interactive-html-overlays/infra \
  --planfile examples/08-interactive-html-overlays/infra/plan.json \
  --graphfile examples/08-interactive-html-overlays/infra/graph.dot \
  --title "What the plan changes" --changes --scale 1 \
  --outfile examples/08-interactive-html-overlays/output/changes.png
gocasso draw --source examples/08-interactive-html-overlays/infra \
  --planfile examples/08-interactive-html-overlays/infra/plan.json \
  --graphfile examples/08-interactive-html-overlays/infra/graph.dot \
  --title "What it costs a month" \
  --cost examples/08-interactive-html-overlays/costs.json --scale 1 \
  --outfile examples/08-interactive-html-overlays/output/costs.png
```

`+` is created, `~` updated, `±` replaced and `-` deleted. For costs, a box has the sum of what is in it, and `?` means that there is no price: here the bucket, which is billed by use, and nobody said how much.

**`--changes` needs a plan that knows your state.** When gocasso plans by itself it leaves the state out, and everything is "create". `aws_s3_bucket.archive` is only in the state, so it has no place in the picture, and a note names it.

## Secrets

Two fake secrets are planted in [infra/main.tf](infra/main.tf): a password in a sensitive variable, which also ends up in the server's `user_data`, and a token in a tag. Neither is in the page:

```sh
! grep -c FAKE examples/08-interactive-html-overlays/output/reports.html
```

<!-- output -->
```text
0
```

`--show-sensitive` turns that off. The page then has a red notice, and only you can read the file:

```sh
page=$(mktemp -d)/open.html
gocasso html --source examples/08-interactive-html-overlays/infra \
  --planfile examples/08-interactive-html-overlays/infra/plan.json \
  --graphfile examples/08-interactive-html-overlays/infra/graph.dot \
  --show-sensitive --outfile "$page"
grep -o -h -E 'FAKE-(redis-password-1234|token-abcdef123456)' "$page" | sort -u
```

<!-- output -->
```text
...
FAKE-redis-password-1234
FAKE-token-abcdef123456
```

What nothing marks as a secret, and whose name and form say nothing, stays visible. **Look at a page before you share it.** Names, addresses and ARNs are not hidden.
