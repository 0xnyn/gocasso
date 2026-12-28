variable "input" {
  type = string
}

resource "null_resource" "aws_part" {
  count    = 2
  triggers = { input = var.input }
}
