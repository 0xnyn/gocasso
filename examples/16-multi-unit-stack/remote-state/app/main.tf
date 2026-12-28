variable "state_bucket" {
  type    = string
  default = "example-state"
}

data "terraform_remote_state" "base" {
  backend = "s3"

  config = {
    bucket = var.state_bucket
    key    = "network/terraform.tfstate"
    region = "eu-west-1"
  }
}

resource "aws_instance" "worker" {
  ami           = "ami-0123456789abcdef0"
  instance_type = "t4g.small"
  subnet_id     = data.terraform_remote_state.base.outputs.app_subnet_id
}
