# Raw plan and graph pairs

`plan.json` (`terraform show -json`) with `graph.dot` (`terraform graph`), for plan-file mode end to end. Copied from TerraVision v0.60.0 (`5294043`) by `tools/oracle/oracle golden import`, scrubbed like the golden cases. No expected graphs: upstream has none for these.

| Case | Terraform | Managed resources | Source |
|---|---|---:|---|
| `hybrid_network` | 1.15.1 | 60 | `main.tf` |
| `glue_catalog_planfile` | 1.15.1 | 3 | `main.tf` |
| `bastion` | 1.13.3 | 29 | None upstream. A different run from the golden case `aws/bastion`, so do not pair them |
