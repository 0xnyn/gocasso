# Overlay fixtures

| File | Origin |
|---|---|
| `scan-checkov-wordpress.json`, `scan-trivy-wordpress.json` | Recorded scans of the golden case `aws/wordpress`; copies from TerraVision 0.60.0, `tests/json/`; see [CREDITS.md](../../CREDITS.md) |
| `scanners/` | What Trivy 0.77.0 (`trivy config`, with its checks of 2026-12-23) and Checkov 3.4.16 write about the code in `scanners/source`, a copy of `examples/02-terraform-aws`, run in their containers; JSON and SARIF of the same scan, with the white space taken out |
| `state-show.json`, `state-v4.json` | Written for gocasso: one state in both forms. The secrets in it are made up |
| `findings.sarif` | Written for gocasso, in the forms that different scanners use to name a resource |
| `source/` | The Terraform code that `findings.sarif` refers to |
| `infracost-eks-basic.json` | Written by hand for the golden case `aws/eks-basic`, to Infracost's format version 0.2 (`outputVersion` in its `internal/output/output.go`, and the recorded output in `cmd/infracost/testdata/breakdown_format_json`). The prices are made up. It has a part without a price, usage with and without an amount, parts of parts, a free resource, an unsupported type and a resource that is not in the code |
| `plans/` | Plans that change something, see below |

## Edited plans

No golden plan deletes or replaces anything. `plans/edit.py` makes these from golden plans: it takes out what TerraVision added to them, plans "no change" for every resource, with made-up values for what a plan to create does not know, and then makes the edits. `internal/overlay/overlaytest` turns them into finished states with the graph and source of the golden case.

| File | From | Edits |
|---|---|---|
| `mixed.json` | `aws/s3-notification-lambda` | The function is updated, with a secret among the changes; the bucket is replaced, deleted first; the permission is replaced, created first; the notification is created; a queue whose block is gone from the code is deleted; the role stays |
| `mixed-state.json` | the same | The state before that plan. The function's memory was changed by hand, and there is a table that the code does not have |
| `destroy.json` | `aws/s3-notification-lambda` | `terraform destroy`: all is deleted |
| `count.json` | `aws/eks-basic` | A count goes from 2 to 1: one subnet and its association are deleted. The node group and the address, which is merged into another node, are updated. A deposed NAT gateway is left over |
| `merged.json` | `aws/waf-alb` | Of the three resources that are drawn as one load balancer, one stays, one is updated, one replaced. The security group, drawn once for each subnet, is updated. The web ACL is created, its association stays |
| `foreach.json` | `gcp/gcp-us10-lb-http` | In a module: the backend service, moved from another key, is updated; the health check is deleted; the address is replaced |
