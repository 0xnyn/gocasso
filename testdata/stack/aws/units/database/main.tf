variable "subnet_ids" {
  type = list(string)
}

resource "aws_db_subnet_group" "main" {
  name       = "main"
  subnet_ids = var.subnet_ids
}

resource "aws_db_instance" "main" {
  identifier           = "main"
  engine               = "postgres"
  instance_class       = "db.t3.micro"
  allocated_storage    = 20
  username             = "app"
  password             = "stack-secret-password"
  db_subnet_group_name = aws_db_subnet_group.main.name
  skip_final_snapshot  = true
}
