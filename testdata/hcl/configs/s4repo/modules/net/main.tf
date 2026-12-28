terraform {
  required_providers {
    archive = { source = "hashicorp/archive" }
  }
}
variable "in" {}
module "child" { source = "../shared_child" }
resource "terraform_data" "n" {
  input = [file("${path.module}/data/n.txt"), file("${path.module}/../../shared/common.txt"), var.in]
}
data "archive_file" "m" {
  type        = "zip"
  source_dir  = "${path.module}/data"
  output_path = "${path.module}/out.zip"
}
