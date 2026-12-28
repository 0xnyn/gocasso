module "shared" {
  source = "../shared"
}

resource "null_resource" "aws_app" {
  triggers = { shared = module.shared.id }
}
