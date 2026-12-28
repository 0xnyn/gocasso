terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
  }
}

resource "random_pet" "aws_zone" {}

module "net" {
  source   = "../../../lib/net"
  for_each = { blue = 1, "green.dot" = 2 }
  zone     = random_pet.aws_zone.id
  copies   = each.value
}

module "tools" {
  source = "../../../lib/leaf"
  count  = 2
  input  = module.net["blue"].id
}

module "local" {
  source = "./local"
  input  = module.net["green.dot"].leaves
}

module "again" {
  source     = "./local"
  input      = ["x"]
  depends_on = [module.tools]
}

resource "null_resource" "aws_app" {
  triggers = { all = join(",", [for m in module.net : m.id]), local = module.local.id }
}
