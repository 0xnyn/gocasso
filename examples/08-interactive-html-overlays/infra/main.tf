terraform {
  required_version = ">= 1.4"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.100"
    }
  }
}

provider "aws" {
  region = "eu-west-1"
}

# FAKE: this password is planted here to show that it does not get into the page.
variable "redis_password" {
  type      = string
  sensitive = true
  default   = "FAKE-redis-password-1234"
}

resource "aws_vpc" "main" {
  cidr_block = "10.50.0.0/16"
}

resource "aws_subnet" "app" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.50.1.0/24"
  availability_zone = "eu-west-1a"
}

resource "aws_subnet" "data" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.50.10.0/24"
  availability_zone = "eu-west-1a"
}

resource "aws_security_group" "reports" {
  name   = "reports"
  vpc_id = aws_vpc.main.id

  ingress {
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_instance" "reports" {
  ami                    = "ami-0123456789abcdef0"
  instance_type          = "m6i.large"
  subnet_id              = aws_subnet.app.id
  vpc_security_group_ids = [aws_security_group.reports.id]

  user_data = <<-SCRIPT
    #!/bin/sh
    export REDIS_HOST=${aws_elasticache_replication_group.sessions.primary_endpoint_address}
    export REDIS_PASSWORD=${var.redis_password}
    export JOBS=${aws_sqs_queue.jobs.url}
    export BUCKET=${aws_s3_bucket.exports.bucket}
    /opt/reports/start
  SCRIPT

  tags = {
    Name = "reports"
    # FAKE as well: a token where nobody would look for one.
    ApiToken = "FAKE-token-abcdef123456"
  }
}

resource "aws_instance" "worker" {
  count = 1

  ami           = "ami-0123456789abcdef0"
  instance_type = "c7i.large"
  subnet_id     = aws_subnet.app.id

  tags = {
    Name  = "reports-worker"
    Queue = aws_sqs_queue.jobs.name
  }
}

resource "aws_elasticache_subnet_group" "sessions" {
  name       = "reports-sessions"
  subnet_ids = [aws_subnet.data.id]
}

resource "aws_elasticache_replication_group" "sessions" {
  replication_group_id       = "reports-sessions"
  description                = "Sessions of the report service"
  node_type                  = "cache.t4g.small"
  subnet_group_name          = aws_elasticache_subnet_group.sessions.name
  auth_token                 = var.redis_password
  transit_encryption_enabled = true
  at_rest_encryption_enabled = true
}

resource "aws_sqs_queue" "jobs" {
  name = "report-jobs"
}

resource "aws_s3_bucket" "exports" {
  bucket = "example-report-exports"
}
