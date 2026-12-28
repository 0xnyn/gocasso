resource "aws_sqs_queue" "shipments" {
  name = "shipments"
}

output "queue_url" {
  value = aws_sqs_queue.shipments.url
}
