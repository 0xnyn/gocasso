# Examples

<img src="../media/gocasso.png" alt="The gocasso gopher" width="140" align="right">

Sixteen small projects, each with its input, the commands and what they draw. The commands in every README are run by a [script](test.sh), so they work as they are written.

## Before you start

gocasso has no release yet. Build it in the top folder of the repository, with [Go](https://go.dev/dl/) 1.21 or later, and put it on the PATH of this terminal:

```sh
go build -o bin/ ./cmd/gocasso
export PATH="$PWD/bin:$PATH"
```

Run all commands from that folder. They write to the `output` folder of the example, over what is there.

Twelve of the examples need no Terraform. None needs a cloud account.

## The examples

| | Example | Shows | Needs, besides gocasso |
|---|---|---|---|
| <a href="01-quickstart-graph-file"><img src="01-quickstart-graph-file/output/photos.png" alt="A diagram from a graph file" height="120"></a> | [01 A diagram from a graph file](01-quickstart-graph-file) | No Terraform, no account: 21 lines of JSON | Nothing |
| <a href="02-terraform-aws"><img src="02-terraform-aws/output/shop.png" alt="A web shop on AWS" height="120"></a> | [02 A web shop on AWS](02-terraform-aws) | A Terraform project of the usual size, planned without an account | Terraform |
| <a href="03-terraform-gcp"><img src="03-terraform-gcp/output/ticketing.png" alt="Ticket sales on Google Cloud" height="120"></a> | [03 Ticket sales on Google Cloud](03-terraform-gcp) | The same for Google Cloud | Terraform |
| <a href="04-terraform-azure"><img src="04-terraform-azure/output/bookings.png" alt="Bookings on Azure" height="120"></a> | [04 Bookings on Azure](04-terraform-azure) | From plan files, or planned without an account | Nothing |
| <a href="05-plan-file-ci"><img src="05-plan-file-ci/output/orders.png" alt="From plan files, as in CI" height="120"></a> | [05 From plan files, as in CI](05-plan-file-ci) | Plan in one place, draw in another, without credentials | Nothing |
| <a href="06-annotations"><img src="06-annotations/output/with-flows.png" alt="Annotations" height="120"></a> | [06 Annotations](06-annotations) | Title, labels, people, boxes of your own, numbered steps | Nothing |
| <a href="07-modules-count-foreach"><img src="07-modules-count-foreach/output/services.png" alt="Modules, count and for_each" height="120"></a> | [07 Modules, count and for_each](07-modules-count-foreach) | How instances and copies are drawn, and `explain` | Nothing |
| <a href="08-interactive-html-overlays"><img src="08-interactive-html-overlays/output/changes.png" alt="Changes, drift, costs, findings" height="120"></a> | [08 Changes, drift, costs, findings](08-interactive-html-overlays) | The interactive page, and signs on a picture | Nothing |
| <a href="09-drawio-roundtrip"><img src="09-drawio-roundtrip/output/before.png" alt="Edit in draw.io" height="120"></a> | [09 Edit in draw.io](09-drawio-roundtrip) | Export, edit, update, and keep the edits | Python |
| <a href="10-corrections-and-compat"><img src="10-corrections-and-compat/output/kw-03.png" alt="Corrections and TerraVision" height="120"></a> | [10 Corrections and TerraVision](10-corrections-and-compat) | The same plan by default, as TerraVision, and with one correction less | Nothing |
| <a href="11-mcp-assistant"><img src="11-mcp-assistant/output/orders.png" alt="With an AI assistant" height="120"></a> | [11 With an AI assistant](11-mcp-assistant) | Set-up for three apps, and a session that you can run | Python |
| <a href="12-ci-github-actions"><img src="12-ci-github-actions/output/after.png" alt="GitHub Actions and pre-commit" height="120"></a> | [12 GitHub Actions and pre-commit](12-ci-github-actions) | Before and after on a pull request | Git, jq |
| <a href="13-terragrunt"><img src="13-terragrunt/output/events.png" alt="Terragrunt" height="120"></a> | [13 Terragrunt](13-terragrunt) | One unit, planned through Terragrunt | Terragrunt, Terraform |
| <a href="14-opentofu"><img src="14-opentofu/output/shop-tofu.png" alt="OpenTofu" height="120"></a> | [14 OpenTofu](14-opentofu) | The web shop again, with the same graph | OpenTofu |
| <a href="15-large-diagrams"><img src="15-large-diagrams/output/services.png" alt="Large diagrams" height="120"></a> | [15 Large diagrams](15-large-diagrams) | 97 resources at three levels of detail | Nothing |
| <a href="16-multi-unit-stack"><img src="16-multi-unit-stack/output/orders.png" alt="Several units, one diagram" height="120"></a> | [16 Several units, one diagram](16-multi-unit-stack) | Five Terragrunt units with exact links, a box for each unit, remote state | Nothing |

Terraform, OpenTofu and Terragrunt download the providers that the code names, so these examples also need a network.

## Where to begin

- **Never used it**: 01, then 02 or 03.
- **For a pipeline**: 05, then 12.
- **To make a diagram say more**: 06. **Less**: 15.
- **Many root modules, or Terragrunt**: 16.
- **Coming from TerraVision**: 10.

The [tutorials](../docs/tutorials/first-diagram.md) go through the same subjects step by step.

## The scripts

| Script | Does |
|---|---|
| [`test.sh`](test.sh) | Runs the commands of all examples and guides in a copy of the repository, and checks what they print and write. `--no-engine` leaves out what needs Terraform, OpenTofu or Terragrunt |
| [`render.sh`](render.sh) | Runs those of the examples here, to draw all pictures again |
| [`make-plan.sh`](make-plan.sh) | Makes `plan.json` and `graph.dot` for code on AWS, without an account |

```text
examples/test.sh bin/gocasso --no-engine
examples/render.sh bin/gocasso
```

The first two need Python 3.9 or later. They hide your cloud credentials from everything that they run.

All names, addresses, prices and passwords in the examples are made up.
