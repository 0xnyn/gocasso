variable "zones" {
  type = list(string)
}

resource "aws_vpc" "this" {
  cidr_block = "10.60.0.0/16"
}

resource "aws_subnet" "private" {
  count = length(var.zones)

  vpc_id            = aws_vpc.this.id
  cidr_block        = "10.60.${count.index}.0/24"
  availability_zone = var.zones[count.index]
}

output "private_subnet_ids" {
  value = aws_subnet.private[*].id
}
