data "terraform_remote_state" "network" {
  backend = "local"
  config = {
    path = "../network/network.tfstate"
  }
}

locals {
  vpc = data.terraform_remote_state.network.outputs.vpc_id
}

resource "null_resource" "aws_server" {
  triggers = {
    subnet = data.terraform_remote_state.network.outputs.subnet.id
  }
}

module "part" {
  source = "./part"
  vpc    = local.vpc
}
