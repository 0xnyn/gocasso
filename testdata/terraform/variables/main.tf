terraform {
  required_providers {
    random = { source = "hashicorp/random" }
  }
}

variable "region" {
  type = string
}

variable "copies" {
  type = number
}

resource "random_pet" "aws_vpc" {
  prefix = "${terraform.workspace}-${var.region}"
}

resource "random_id" "aws_subnet" {
  count       = var.copies
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}
