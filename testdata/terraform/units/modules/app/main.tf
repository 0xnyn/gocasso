variable "subnet" {
  type = string
}

resource "null_resource" "aws_server" {
  triggers = { subnet = var.subnet }
}

module "part" {
  source = "./part"
  input  = null_resource.aws_server.id
}
