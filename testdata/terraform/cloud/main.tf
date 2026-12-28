terraform {
  required_providers {
    random = { source = "hashicorp/random" }
  }
  cloud {
    organization = "gocasso-test-does-not-exist"
    workspaces {
      name = "none"
    }
  }
}

resource "random_pet" "aws_vpc" {}

resource "random_id" "aws_subnet" {
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}
