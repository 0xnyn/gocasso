variable "input" {
  type = list(string)
}

resource "null_resource" "aws_local" {
  triggers = { input = join(",", var.input) }
}

output "id" {
  value = null_resource.aws_local.id
}
