terraform {
  required_providers {
    archive = { source = "hashicorp/archive" }
  }
}
variable "from_tfvars" { type = string }
variable "from_auto" { type = string }
variable "which" { default = "main" }

module "net" {
  source = "../../../modules/net"
  in     = var.from_auto
}
module "local" { source = "./modules/local" }

resource "terraform_data" "paths" {
  input = {
    file       = file("${path.module}/files/a.txt")
    root_file  = file("${path.root}/files/sub/b.txt")
    parent     = file("../../../shared/common.txt")
    parent_mod = file("${path.module}/../../../shared/common.txt")
    linkdir    = file("${path.module}/shared_link/common.txt")
    tpl        = templatefile("${path.root}/tpl/x.tftpl", { name = var.from_tfvars })
    glob_dir   = join(",", fileset("${path.module}/files", "**"))
    glob_root  = join(",", fileset(path.module, "files/**"))
    glob_star  = join(",", fileset(path.module, "**/*.txt"))
    cwd_base   = basename(path.cwd)
    cwd_parent = basename(dirname(abspath(path.root)))
    which      = var.which
    md5        = filemd5("${path.module}/existing.zip")
  }
}

data "archive_file" "dir" {
  type        = "zip"
  source_dir  = "${path.module}/lambda"
  output_path = "${path.module}/build/lambda.zip"
}
data "archive_file" "over_existing" {
  type        = "zip"
  source_file = "${path.module}/files/a.txt"
  output_path = "${path.module}/existing.zip"
  depends_on  = [data.archive_file.dir]
}
resource "terraform_data" "zip" {
  input = data.archive_file.dir.output_base64sha256
}
