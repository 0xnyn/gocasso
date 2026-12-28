# Included by every unit. The backend does not exist: no unit may reach it.
generate "backend" {
  path      = "backend.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOT
terraform {
  backend "s3" {
    bucket = "gocasso-test-does-not-exist"
    key    = "${path_relative_to_include()}/terraform.tfstate"
    region = "us-east-1"
  }
}
EOT
}
