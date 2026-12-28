resource "random_pet" "aws_vpc" {}

resource "random_id" "aws_subnet" {
  byte_length = 2
  prefix      = random_pet.aws_vpc.id
}

output "aws_subnet_id" {
  value = random_id.aws_subnet.hex
}
