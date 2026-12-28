variable "zone" {
  type = string
}

variable "copies" {
  type = number
}

resource "random_id" "aws_vpc" {
  byte_length = 2
  prefix      = var.zone
}

module "leaf" {
  source = "../leaf"
  count  = var.copies
  input  = random_id.aws_vpc.hex
}

module "sub-net" {
  source = "./sub"
  input  = module.leaf[0].id
}

output "id" {
  value = random_id.aws_vpc.hex
}

output "leaves" {
  value = module.leaf[*].id
}
