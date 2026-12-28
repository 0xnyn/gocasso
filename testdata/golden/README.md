# Golden cases

41 cases imported from TerraVision v0.60.0 (commit `5294043`, unreleased) by `tools/oracle`. See [INDEX.md](INDEX.md) for the list and `index.json` for the same data by machine. Do not edit files here by hand; re-import, or record a deviation.

## Files in a case

| File | Content | Test tier (Part 7) |
|---|---|---|
| `input.tfdata.json` | Upstream's debug dump, scrubbed, otherwise byte for byte | A, C, D |
| `plan.json` | Its `plandata`: the `terraform show -json` document | B, C |
| `tfgraph.json` | `terraform graph`, already converted from DOT by `dot -Txdot_json` | B, C |
| `base.json` | Recorded base graph: `graphdict`, `meta_data`, `node_list`, `hidden` | B (expected), A (input) |
| `steps/NN-<step>.json` | The reference's state after each enrichment step | D |
| `expected.json` | Upstream's expected graph, scrubbed | A, C |
| `oracle-final.json` | What the pinned reference produces now | A, C |
| `base.recaptured.json`, `expected.recaptured.json` | Stale cases only: base graph rebuilt from the plan, and the final graph that follows from it | B, C |
| `manifest.json` | What produced the step files, with hashes | |
| `case.yaml` | Provenance, counts, staleness, order sensitivity, notes | |

## Rules for a harness

1. **Read objects in order.** Key order in `base.json` and the step files is the reference's insertion order, and five cases depend on it.
2. **Step files are deltas.** `state.graphdict` is always there; other keys only when that step changed them. Overlay 00 to N on `input.tfdata.json`.
3. **Compare step graphs by content, not order.** In 14 cases the order inside a step comes from Python's hash seed. Final graphs are stable.
4. **Compare lists as multisets.** Two expected files have unsorted lists, because upstream renames types to `tv_...` after sorting; `eks-self-managed` lists one target twice.
5. **Step files use internal type names; `expected.json` uses public ones.** `aws_fargate` in `steps/` is `tv_aws_fargate` in the export. The rename happens after the last step.
6. **Do not require closure.** All 32 AWS cases point at `aws_iam_group.of_services`, which is never a node.
7. **For build + enrich (tier C), use the recaptured files in stale cases.** The recorded base graph came from older code. Four of the five reach a different final graph.
8. **`plan.json` is not quite Terraform's output.** Upstream fills unknown values into `change.after` and adds a `module` key before dumping.
9. **The parsed HCL is in python-hcl2 4.3 shape** except in `agentcore`. v0.60 parses with 8.2, which writes `jsonencode({...})` arguments differently. Re-parsing the sources at hand (34 cases, two of them only in part) with 8.2 changed no final graph.

## Scrubbing

Applied as text replacement, with one mapping for the whole corpus, so formatting and key order are untouched.

| Original | Placeholder |
|---|---|
| 12-digit account IDs | `100000000001` and up, in ascending order of the original |
| `/Users/<name>`, `/home/<name>/git`, `/var/folders/...`, `/tmp/tmp........` | `/Users/dev`, `/home/dev/git`, `/var/folders/xx/scrubbed`, `/tmp/tmpscrubbed` |
| IAM unique IDs, S3 canonical IDs, Azure subscription and tenant IDs, SSO role sessions | Numbered placeholders |
| The name of a real project, in resource addresses, bucket names and tags of `nested-modules`; its domain | `gocasso-demo`; `gocasso-demo.example.com` |
| An e-mail address of that project | `pgadmin@example.com` |
| Public addresses (`public_ip`) | `203.0.113.1` and up, in the order of the originals as text |
| UUIDs of KMS keys and of the secret of a database | `00000000-0000-4000-8000-000000000001` and up |
| The part of a host name of RDS or a load balancer that AWS made up | Numbered, as long as the original |

Existing placeholders (`123456789012`, `123456789123`, `111111111111`) are kept. Every case was replayed before and after: scrubbing the original's step files gives the scrubbed input's step files exactly in 40 cases. In `nested-modules` the new project name sorts before other modules where the old one came after them, so keys and lists are in another order from some steps on (`scrubbing_changes_order` in its `case.yaml`); without regard to order, every step and the final graph are the same. The files are what the reference makes of the scrubbed input.

The project name and the other names are found by where they stand, so the originals are in no file here, `golden.py` included.

**Left in on purpose**: `patrickchugh` in GitHub and registry URLs, which are public module sources, and IDs of AWS resources such as `vpc-...` and `vpce-...`, which name nobody.

## Commands

```sh
tools/oracle/oracle golden check    # every case still reproduces exactly
```
