variable "subnet_id" {
  type = string
}

variable "security_group_id" {
  type = string
}

resource "aws_instance" "web" {
  ami                    = "ami-12345678"
  instance_type          = "t3.micro"
  subnet_id              = var.subnet_id
  vpc_security_group_ids = [var.security_group_id]
}

resource "aws_s3_bucket" "logs" {
  bucket = "gocasso-test-logs"
}
