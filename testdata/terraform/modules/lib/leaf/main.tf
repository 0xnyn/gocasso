variable "input" {
  type = string
}

resource "null_resource" "aws_leaf" {
  triggers = { input = var.input }
}

output "id" {
  value = null_resource.aws_leaf.id
}
