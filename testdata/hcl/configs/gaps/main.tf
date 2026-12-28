terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
    tls    = { source = "hashicorp/tls" }
  }
}

resource "random_pet" "dyn" {}
resource "random_pet" "dyn_static" {}
resource "random_pet" "pre" {}
resource "random_pet" "post" {}
resource "random_pet" "prov" {}
resource "random_pet" "conn" {}
resource "random_pet" "rtb" {}
resource "random_pet" "provcfg" {}
resource "random_pet" "chk" {}
resource "random_pet" "out_pre" {}

resource "tls_private_key" "k" {
  algorithm = "ED25519"
}

# dynamic block
resource "tls_cert_request" "dynamic" {
  private_key_pem = tls_private_key.k.private_key_pem
  dynamic "subject" {
    for_each = [random_pet.dyn.id]
    content {
      common_name = subject.value
    }
  }
}

# the same thing with a static block, as a control
resource "tls_cert_request" "static" {
  private_key_pem = tls_private_key.k.private_key_pem
  subject {
    common_name = random_pet.dyn_static.id
  }
}

resource "null_resource" "conditions" {
  lifecycle {
    precondition {
      condition     = random_pet.pre.length > 0
      error_message = "x"
    }
    postcondition {
      condition     = random_pet.post.length > 0
      error_message = "x"
    }
  }
}

resource "null_resource" "rtb" {
  lifecycle {
    replace_triggered_by = [random_pet.rtb.id]
  }
}

resource "null_resource" "provisioned" {
  connection {
    type = "ssh"
    host = random_pet.conn.id
  }
  provisioner "local-exec" {
    command = "echo ${random_pet.prov.id}"
  }
}

# provider configuration that depends on a resource
provider "tls" {
  alias = "p"
  proxy {
    url      = "http://localhost:1"
    username = random_pet.provcfg.id
  }
}

resource "tls_private_key" "via_provider" {
  provider  = tls.p
  algorithm = "ED25519"
}

module "child" {
  source = "./modules/child"
  in     = random_pet.dyn.id
}

resource "null_resource" "uses_child" {
  triggers = { v = module.child.out }
}

check "c" {
  assert {
    condition     = random_pet.chk.length > 0
    error_message = "x"
  }
}

resource "terraform_data" "td" {
  input            = null_resource.rtb.id
  triggers_replace = [null_resource.conditions.id]
}
