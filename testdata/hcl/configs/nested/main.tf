terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
  }
}

resource "random_pet" "root" {}

resource "random_pet" "gate" {}

module "net" {
  source   = "./modules/net"
  for_each = toset(["eu.west/1", "us[east]"])
  name     = each.key
  parent   = random_pet.root.id
}

module "app" {
  source     = "./modules/app"
  count      = 2
  net_ids    = [for n in module.net : n.id]
  first      = module.net["eu.west/1"].id
  whole      = module.net
  depends_on = [random_pet.gate]
}

resource "random_pet" "names" {
  count  = 1
  length = 1
}

# module expansion that depends on a resource
module "per_name" {
  source   = "./modules/leaf"
  for_each = { for i, p in random_pet.names : tostring(i) => p.length }
  in       = each.value
}

resource "null_resource" "after_module" {
  depends_on = [module.app]
}

resource "null_resource" "uses_output" {
  triggers = { x = module.app[0].out }
}

output "all" {
  value = module.app[*].out
}
