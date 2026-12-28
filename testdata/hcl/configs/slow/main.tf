terraform {
  required_providers { external = { source = "hashicorp/external" } }
}
data "external" "sleep" {
  program = ["sh", "-c", "sleep 47; echo '{}'"]
}
resource "terraform_data" "a" { input = data.external.sleep.result }
