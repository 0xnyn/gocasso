terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
  }
}
resource "random_pet" "a" {}
resource "random_pet" "b" {}
resource "random_id" "c" {
  count       = 2
  byte_length = 2
}
locals {
  l1     = random_pet.a.id
  l2     = "${local.l1}-x"
  l3     = { k = local.l2, b = random_pet.b.id }
  ids    = [for c in random_id.c : c.hex]
  tags   = { env = "dev" }
  mod_in = local.l3
}
resource "null_resource" "chain" {
  triggers = { v = local.l3.k }
}
resource "null_resource" "ids" {
  triggers = { v = join(",", local.ids) }
}
resource "null_resource" "constant" {
  triggers = local.tags
}
resource "null_resource" "fe" {
  for_each = local.tags
  triggers = { v = each.value }
}
module "a" {
  source = "./modules/a"
  in     = local.mod_in
}
module "b" {
  source = "./modules/b"
  in     = module.a.out
}
resource "null_resource" "end" {
  triggers = { v = module.b.out }
}
