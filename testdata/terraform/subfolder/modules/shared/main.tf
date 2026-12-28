resource "null_resource" "aws_shared" {}

output "id" {
  value = null_resource.aws_shared.id
}
