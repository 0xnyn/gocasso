resource "aws_instance" "web" {
  count         = 2
  instance_type = "t3.micro"
}
