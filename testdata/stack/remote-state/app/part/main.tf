variable "vpc" {
  type = string
}

resource "null_resource" "aws_group" {
  triggers = {
    vpc = var.vpc
  }
}
