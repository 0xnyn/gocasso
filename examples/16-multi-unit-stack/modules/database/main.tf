variable "subnet_ids" {
  type = list(string)
}

resource "aws_db_subnet_group" "orders" {
  name       = "orders"
  subnet_ids = var.subnet_ids
}

resource "aws_db_instance" "orders" {
  identifier                  = "orders"
  engine                      = "postgres"
  instance_class              = "db.t4g.medium"
  allocated_storage           = 50
  multi_az                    = true
  db_subnet_group_name        = aws_db_subnet_group.orders.name
  username                    = "orders"
  manage_master_user_password = true
  skip_final_snapshot         = true
}

output "endpoint" {
  value = aws_db_instance.orders.endpoint
}
