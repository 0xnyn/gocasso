variable "in" {}
locals {
  # same name as a root local, different meaning
  l1  = var.in.b
  out = null_resource.a.id
}
resource "null_resource" "a" {
  triggers = { v = local.l1 }
}
output "out" { value = local.out }
