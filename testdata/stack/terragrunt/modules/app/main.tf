variable "name" {
  type = string
}

variable "subnet_id" {
  type = string
}

variable "first_subnet" {
  type = string
}

variable "store_endpoint" {
  type = string
}

variable "settings" {
  type = object({
    store = object({ endpoint = string })
    zones = list(object({ name = string }))
  })
}

variable "peers" {
  type = list(string)
}

variable "constant" {
  type = string
}

variable "unused" {
  type = string
}

variable "label" {
  type = string
}

locals {
  store = var.settings.store
}

resource "null_resource" "aws_server" {
  triggers = {
    subnet = var.subnet_id
    label  = var.label
  }
}

resource "null_resource" "aws_first" {
  triggers = {
    subnet = var.first_subnet
  }
}

resource "null_resource" "aws_worker" {
  triggers = {
    endpoint = local.store.endpoint
  }
}

resource "null_resource" "aws_record" {
  triggers = {
    zone = var.settings.zones[0].name
  }
}

resource "null_resource" "aws_peer" {
  count = length(var.peers)
}

resource "null_resource" "aws_constant" {
  triggers = {
    constant = var.constant
  }
}

resource "null_resource" "aws_included" {
  triggers = {
    endpoint = var.store_endpoint
  }
}

module "part" {
  source = "./part"
  name   = var.name
}

output "server_id" {
  value = null_resource.aws_server.id
}

output "vpc_name" {
  value = var.name
}
