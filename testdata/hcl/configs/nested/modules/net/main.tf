terraform {
  required_providers {
    random = { source = "hashicorp/random" }
  }
}
variable "name" {}
variable "parent" {}
resource "random_id" "vpc" {
  byte_length = 2
  keepers     = { n = var.name, p = var.parent }
}
module "leaf" {
  source   = "../leaf"
  for_each = toset(["k.1", "k/2"])
  in       = random_id.vpc.hex
}
output "id" { value = random_id.vpc.hex }
output "leaf_ids" { value = [for l in module.leaf : l.id] }
