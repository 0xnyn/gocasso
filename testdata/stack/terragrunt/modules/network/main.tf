resource "random_pet" "aws_vpc" {}

resource "random_id" "aws_subnet" {
  count       = 2
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}

module "zone" {
  source = "./zone"
  prefix = random_pet.aws_vpc.id
}

locals {
  zone = module.zone.name
}

output "vpc_id" {
  value = random_pet.aws_vpc.id
}

output "subnet_ids" {
  value = random_id.aws_subnet[*].hex
}

output "net" {
  value = {
    vpc          = random_pet.aws_vpc.id
    first_subnet = random_id.aws_subnet[0].hex
  }
}

output "zone-name" {
  value = local.zone
}

output "constant" {
  value = "eu"
}
