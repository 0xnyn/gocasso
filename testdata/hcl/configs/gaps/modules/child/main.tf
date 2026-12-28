variable "in" {
  validation {
    condition     = var.in != ""
    error_message = "x"
  }
}
resource "null_resource" "a" {}
resource "null_resource" "b" {
  triggers = { v = var.in }
}
output "out" {
  value      = null_resource.a.id
  depends_on = [null_resource.b]
}
