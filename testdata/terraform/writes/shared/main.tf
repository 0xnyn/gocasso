data "archive_file" "shared" {
  type        = "zip"
  source_file = "${path.module}/main.tf"
  output_path = "${path.module}/shared.zip"
}

output "sum" {
  value = data.archive_file.shared.output_base64sha256
}
