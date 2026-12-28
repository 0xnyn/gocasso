variable "input" {
  type = string
}

resource "null_resource" "aws_sub-net" {
  count    = 2
  triggers = { input = var.input }
}
