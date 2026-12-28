terraform {
  required_providers {
    null = { source = "hashicorp/null" }
  }
}
variable "in" {}
resource "null_resource" "leaf" {
  triggers = { in = jsonencode(var.in) }
}
resource "null_resource" "leaf-static" {}
output "id" { value = null_resource.leaf.id }
output "static" { value = null_resource.leaf-static.id }
