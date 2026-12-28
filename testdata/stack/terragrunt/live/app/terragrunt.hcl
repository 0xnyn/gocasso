include "root" {
  path = find_in_parent_folders("root.hcl")
}

include "common" {
  path = "${get_terragrunt_dir()}/../common.hcl"
}

locals {
  prefix = "app"
  # Terragrunt knows no dependency in locals, so this is a plain text.
  not_a_reference = "dependency.network.outputs.vpc_id"
}

terraform {
  source = "../../modules//app"
}

dependency "network" {
  config_path = "../network"
  mock_outputs = {
    vpc_id     = "mock-vpc"
    subnet_ids = ["mock-a", "mock-b"]
    net        = { vpc = "mock-vpc", first_subnet = "mock-a" }
    zone-name  = "mock-zone"
    constant   = "mock"
  }
}

# A name with a hyphen, which TerraVision does not find.
dependency "data-stores" {
  config_path = "../data-stores"
  mock_outputs = {
    endpoint = "mock-endpoint"
  }
}

inputs = merge(
  { name = "replaced below" },
  {
    # Two units in one text.
    name = "${local.prefix}-${dependency.network.outputs.vpc_id}-${dependency.data-stores.outputs.endpoint}"
    # One of a list.
    subnet_id = dependency.network.outputs.subnet_ids[0]
    # One attribute of an output that is an object.
    first_subnet = dependency.network.outputs.net.first_subnet
    # Nested, each part from another unit.
    settings = {
      store = { endpoint = dependency.data-stores.outputs.endpoint }
      zones = [{ name = dependency.network.outputs["zone-name"] }]
    }
    # Inside a function and a for expression.
    peers = [for id in concat(dependency.network.outputs.subnet_ids, ["static"]) : upper(id)]
    # Made of no resource.
    constant = dependency.network.outputs.constant
    # Used by no resource.
    unused = dependency.network.outputs.vpc_id
    label  = local.not_a_reference
  },
)
