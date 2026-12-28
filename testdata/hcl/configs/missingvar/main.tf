variable "region" { type = string }
variable "vpc_cidr" { type = string }
resource "terraform_data" "a" { input = "${var.region}${var.vpc_cidr}" }
