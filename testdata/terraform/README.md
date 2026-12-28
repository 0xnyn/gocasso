# Terraform fixtures

Small configurations that plan without any cloud account, for the end-to-end tests of `internal/ingest` and `internal/build`. They use only the null, random, local, tls, time and archive providers.

The base graph needs a cloud provider. The reference takes a resource for one of AWS if any part of its address starts with `aws_`, its name included, so the resources here have such names: `random_pet.aws_vpc`. `no-cloud` has none, on purpose. Enrichment goes by the types in the source instead, so these fixtures cannot be drawn.

| Folder | What it covers |
|---|---|
| `basic` | `count`, `for_each` with awkward keys, references between instances, locals, a data source, `depends_on`, a dynamic block |
| `modules` | The root module is `envs/prod/app`. Modules inside and outside it, nested, with `count` and `for_each`; one module called twice |
| `backend` | An S3 backend, set again in an override file that sorts late |
| `cloud` | A `cloud` block |
| `variables` | A required variable, variable files, a workspace |
| `writes` | Data sources that write files during the plan, into the root module and a shared one |
| `units` | Terragrunt: two units in `live`, one with a dependency on the other, a generated S3 backend, modules outside the units |
| `subfolder` | Terragrunt: a source with a double slash above the unit itself, a module beside the module, and nothing generated. Not recorded; `TestSubfolder` in `internal/ingest/terragrunt` plans it |
| `azure` | Two configurations of the azurerm provider with settings of a login. Not recorded; `TestAzurePlan` in `internal/ingest/tfexec` plans it with a placeholder sign-in |
| `no-cloud` | No cloud resource at all, which is an error |

`recorded/` in a folder has the plan as JSON and the graph as DOT of Terraform 1.17.3 and OpenTofu 1.13.13. `base.jsonl` has the base graph that the reference builds from each. `terraform-full.dot` and `tofu-full.dot` are the output of `graph -type=plan`; `graph.dot` is that of plain `terraform graph`. The path of the repository is replaced by `/project`.

Record again with real engines and the reference:

```sh
GOMAXPROCS=2 GOCASSO_RECORD=1 go test -tags 'e2e pyoracle' -p 1 -run TestFixtures ./internal/build
```
