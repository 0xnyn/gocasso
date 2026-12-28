variable "name" {
  type = string
}

variable "instances" {
  type = number
}

variable "subnet_ids" {
  type = list(string)
}

resource "aws_instance" "app" {
  count = var.instances

  ami           = "ami-0123456789abcdef0"
  instance_type = "t3.medium"
  subnet_id     = var.subnet_ids[count.index]

  tags = {
    Name  = "${var.name}-${count.index}"
    Queue = aws_sqs_queue.jobs.name
  }
}

resource "aws_sqs_queue" "jobs" {
  name = "${var.name}-jobs"
}
