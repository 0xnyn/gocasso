variable "backend" {
  type = string
}

variable "network" {
  type = string
}

resource "null_resource" "aws_cdn" {
  triggers = {
    backend = var.backend
  }
}

resource "null_resource" "aws_tagged" {
  triggers = {
    network = var.network
  }
}
