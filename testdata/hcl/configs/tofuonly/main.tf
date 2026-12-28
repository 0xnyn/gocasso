terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
  }
}
resource "random_pet" "x" {}
resource "random_pet" "k" {}
resource "null_resource" "enabled" {
  lifecycle {
    enabled = random_pet.x.length > 0
  }
}
resource "null_resource" "after_enabled" {
  triggers = { v = null_resource.enabled != null ? "y" : "n" }
}
ephemeral "random_password" "p" {
  length = random_pet.k.length + 6
}
locals { which = "tf" }
