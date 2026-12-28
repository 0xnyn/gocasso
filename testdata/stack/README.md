# Stacks

Root modules that are planned apart and drawn as one, for `internal/stack`. Each folder has an `expected.txt`: the connections between its units, written by hand from the code.

| Folder | What it covers | Providers |
|---|---|---|
| `terragrunt` | Five units in a chain, with awkward `inputs`; one has no `mock_outputs` and cannot be planned | null, random |
| `remote-state` | Two root modules, joined by `terraform_remote_state` | null, random |
| `aws` | The same resources in four units (`units`) and in one root module (`whole`); the diagrams must be equal | aws, with placeholder credentials |

The plans are real, by Terraform 1.17.3 (`aws`, `remote-state`) and OpenTofu 1.13.13 with Terragrunt 1.2.4 (`terragrunt`). `full.dot` is the output of `tofu graph -type=plan` for the module of a unit. The path of the repository is replaced by `/project` and the time by a fixed one. The password in `aws` is made up; a test checks that it is redacted.

Record again, with credentials hidden and the network closed to the providers:

```sh
GOMAXPROCS=2 GOCASSO_RECORD=1 go test -tags e2e -p 1 -parallel 1 -run 'WithEngines|TestFullGraphs' ./internal/stack
```
