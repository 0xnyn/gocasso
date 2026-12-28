# Read by TestSARIF for the positions of its blocks; never planned.
resource "aws_s3_bucket" "logs" {
  bucket = "logs"
}

variable "x" {}

data "aws_ami" "base" {
  most_recent = true
}
