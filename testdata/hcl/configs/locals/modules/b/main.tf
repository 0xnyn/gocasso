variable "in" {}
locals {
  l1 = var.in
}
resource "null_resource" "b" {
  triggers = { v = local.l1 }
}
output "out" { value = null_resource.b.id }
