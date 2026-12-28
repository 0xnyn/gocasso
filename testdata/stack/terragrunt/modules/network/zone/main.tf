variable "prefix" {
  type = string
}

resource "random_string" "aws_route53_zone" {
  length = 8
  keepers = {
    prefix = var.prefix
  }
}

output "name" {
  value = random_string.aws_route53_zone.result
}
