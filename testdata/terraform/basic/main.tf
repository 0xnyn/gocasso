terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
    tls    = { source = "hashicorp/tls" }
    time   = { source = "hashicorp/time" }
    local  = { source = "hashicorp/local" }
  }
}

locals {
  names  = ["one", "two"]
  vpc_id = random_pet.aws_vpc.id
}

data "local_file" "aws_notes" {
  filename = "${path.module}/notes.txt"
}

resource "random_pet" "aws_vpc" {
  length = 2
}

# Its name starts with that of the next one.
resource "random_id" "aws_web_admin" {
  byte_length = 4
  prefix      = random_pet.aws_vpc.id
}

resource "random_id" "aws_web" {
  count       = length(local.names)
  byte_length = 4
  keepers     = { vpc = local.vpc_id }
}

resource "null_resource" "aws_rule" {
  for_each = toset(["plain", "10.0.0.0/16", "a.b-c", "with space", "quo\"te"])
  triggers = { web = random_id.aws_web[0].hex, key = each.key }
}

resource "null_resource" "aws_peer" {
  for_each   = null_resource.aws_rule
  triggers   = { rule = each.value.id }
  depends_on = [random_id.aws_web_admin]
}

resource "time_static" "aws_created" {
  triggers = { notes = data.local_file.aws_notes.content }
}

resource "tls_private_key" "aws_key" {
  algorithm = "ED25519"
}

resource "tls_cert_request" "aws_cert" {
  private_key_pem = tls_private_key.aws_key.private_key_pem
  dynamic "subject" {
    for_each = [random_id.aws_web[1].hex]
    content {
      common_name = subject.value
    }
  }
}

resource "terraform_data" "aws_last" {
  input      = "static"
  depends_on = [time_static.aws_created, tls_cert_request.aws_cert]
}

output "web" {
  value = random_id.aws_web[*].hex
}
