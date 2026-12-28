variable "vpc_id" {
  type = string
}

resource "null_resource" "aws_db_instance" {
  triggers = {
    vpc = var.vpc_id
  }
}

output "endpoint" {
  value = null_resource.aws_db_instance.id
}
