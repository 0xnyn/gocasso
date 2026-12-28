---
title: "Exit codes"
description: "What the exit code of gocasso means."
---

Use these in scripts and pipelines. Warnings do not change the exit code.

| Code | Meaning |
|---|---|
| 0 | Success, perhaps with warnings |
| 1 | The command failed, or `doctor` found a problem |
| 2 | The command line was wrong; nothing was done |
| 3 | `validate` found errors in the file, or it is not JSON or YAML |
| 130 | Interrupted. Terraform and its providers were stopped, and the private copy removed |

## Next

- [Exit codes, limits and timeouts in pipelines](../workflows/ci/limits.md)
