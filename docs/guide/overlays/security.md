---
title: "Security findings"
description: "Show the findings of Checkov or Trivy on the interactive page."
---

Use this to see where a scanner complains. Findings are shown by the `html` format only.

```sh
example=examples/08-interactive-html-overlays
gocasso html --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --findings $example/findings.sarif --outfile review.html
```

![A web page with findings](../../img/examples/08.png)

## The options

- `--findings results.sarif` reads a file: SARIF, or the JSON of Checkov or Trivy. It can be repeated.
- `--security auto` (or `checkov`, `trivy`) runs a scanner on the plan, if one is installed.

```sh
gocasso html --source ./infra --security auto
```

## What is read

| Source | Notes |
|---|---|
| SARIF 2.1.0 | Resource from the logical location, else from properties of the result, else from the file and line if the source is there. Severity from `security-severity`, a named severity, or the level. Passed, suppressed and absent results are left out |
| Checkov JSON | Full addresses. No severity without a Prisma Cloud API key |
| Trivy JSON | No module path, so a finding is on every resource with that type and name |

`--security` runs Checkov or Trivy if one is on the `PATH`, for at most ten minutes. The plan is written to a private temporary folder. Whether a scanner uses the network is up to the scanner.

## What can go wrong

- Without a scanner installed, `--security` is an error that says how to install one, or to pass a file with `--findings`.

## Next

- [The interactive page](../output/html.md)
- [Secrets](./secrets.md)
- [Example 08](../../examples/08-interactive-html-overlays.md)
