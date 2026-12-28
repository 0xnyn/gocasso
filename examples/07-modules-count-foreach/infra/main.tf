terraform {
  required_version = ">= 1.4"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.100"
    }
  }
}

provider "aws" {
  region = "eu-west-1"
}

# A module that is called once. Its subnets have a count.
module "network" {
  source = "./modules/network"

  zones = ["eu-west-1a", "eu-west-1b"]
}

# A module that is called for each service, with a different count in each.
module "service" {
  source = "./modules/service"

  for_each = {
    orders   = { instances = 2 }
    invoices = { instances = 1 }
  }

  name       = each.key
  instances  = each.value.instances
  subnet_ids = module.network.private_subnet_ids
}

# for_each over names.
resource "aws_s3_bucket" "store" {
  for_each = toset(["documents", "exports"])

  bucket = "example-${each.key}"
}
