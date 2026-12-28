# Bookings on Azure, from plan files

A load balancer in front of a scale set in two zones, a network security group, Redis behind a private endpoint, and a storage account.

![Bookings: a scale set in two zones behind a load balancer](output/bookings.png)

## Plan it, without an account

`--mockcreds` works for Azure as for [AWS](../02-terraform-aws). The `azurerm` provider signs in when it starts, so gocasso answers that itself, on this machine and with a token that is worth nothing:

<!-- needs: terraform -->
<!-- skip: it downloads the azurerm provider, which is large; run it by hand -->
```sh
gocasso draw --source examples/04-terraform-azure/infra --mockcreds \
  --title "Bookings on Azure" --outfile bookings.png
```

We ran this with Terraform 1.17.3 and version 4.81.0 of the provider, which takes 220 MB. Data sources that look up existing resources cannot work that way, and neither can the providers `azuread` and `azapi`; there are none here. [Planning Terraform code](../../docs/guide/inputs/mockcreds.md#azure) has the limits.

## Run it, from plan files

The plan is in this folder already, so this does not even need Terraform. The picture above is from here:

```sh
gocasso draw --source examples/04-terraform-azure/infra \
  --planfile examples/04-terraform-azure/infra/plan.json \
  --graphfile examples/04-terraform-azure/infra/graph.dot \
  --title "Bookings on Azure" --format png,svg --scale 1 \
  --outfile examples/04-terraform-azure/output/bookings.png
```

[Example 05](../05-plan-file-ci) explains the three files.

## What to look at

- The **resource group** is the outer box. The virtual network is in it, and what has no subnet is beside the network.
- The scale set is one resource with `zones = ["1", "2"]`, drawn **once in each zone**.
- The **network security group** is a badge on its subnet, not a box.
- **The load balancer points at its public IP**, as it depends on it, though requests go the other way: from the users to the address, and from there to the load balancer.
- Redis is not in the network. Its private endpoint is, in the subnet `data`.

## Where the plan is from

With a login, make the files as in [example 05](../05-plan-file-ci). We made these without one: `terraform test` can replace a provider by a mock that knows its schema and asks nobody, and prints a plan. [make-plan.sh](make-plan.sh) does that. It needs Terraform 1.7 or later, jq and the network:

<!-- skip: it downloads the azurerm provider, which is large; run it by hand -->
```sh
examples/04-terraform-azure/make-plan.sh
```

Such a plan has everything that the code says and nothing that only Azure knows. For a diagram that is nearly always enough. It is no substitute for a real plan before you apply.
