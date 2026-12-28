terraform {
  required_providers {
    random = { source = "hashicorp/random" }
  }
  backend "s3" {
    bucket = "gocasso-test-does-not-exist"
    key    = "state"
    region = "eu-west-1"
  }
}

resource "random_pet" "aws_vpc" {}

resource "random_id" "aws_subnet" {
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}
