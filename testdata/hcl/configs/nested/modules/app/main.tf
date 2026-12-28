variable "net_ids" {}
variable "first" {}
variable "whole" {}
module "inner" {
  source = "../leaf"
  in     = var.net_ids
}
module "inner_first" {
  source = "../leaf"
  in     = var.first
}
module "inner_whole" {
  source = "../leaf"
  in     = var.whole
}
output "out" { value = module.inner.id }
