terraform {
  required_providers {
    archive = { source = "hashicorp/archive" }
    random  = { source = "hashicorp/random" }
  }
}

data "archive_file" "new" {
  type        = "zip"
  source_dir  = "${path.module}/data"
  output_path = "${path.module}/build/new.zip"
}

data "archive_file" "existing" {
  type        = "zip"
  source_dir  = "${path.root}/data"
  output_path = "${path.root}/existing.zip"
}

module "shared" {
  source = "../shared"
}

resource "random_id" "aws_function" {
  byte_length = 2
  keepers = {
    new      = data.archive_file.new.output_base64sha256
    existing = data.archive_file.existing.output_base64sha256
    here     = abspath(path.module)
    outside  = file("${path.module}/../outside.txt")
  }
}
