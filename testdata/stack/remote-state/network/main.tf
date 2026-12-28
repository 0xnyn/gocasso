terraform {
  backend "local" {
    path = "network.tfstate"
  }
}

resource "random_pet" "aws_vpc" {}

resource "random_id" "aws_subnet" {
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}

output "vpc_id" {
  value = random_pet.aws_vpc.id
}

output "subnet" {
  value = {
    id = random_id.aws_subnet.hex
  }
}
