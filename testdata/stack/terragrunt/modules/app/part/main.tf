variable "name" {
  type = string
}

resource "null_resource" "aws_named" {
  for_each = toset(["a", "b.c"])
  triggers = {
    name = "${var.name}-${each.key}"
  }
}
