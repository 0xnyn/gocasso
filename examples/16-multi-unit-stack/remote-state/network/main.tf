terraform {
  backend "s3" {} # the settings come from -backend-config
}

resource "aws_vpc" "main" {
  cidr_block = "10.70.0.0/16"
}

resource "aws_subnet" "app" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.70.1.0/24"
  availability_zone = "eu-west-1a"
}

output "app_subnet_id" {
  value = aws_subnet.app.id
}
