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

variable "consumer" {
  description = "Name of the service that reads the events"
  type        = string
}

resource "aws_kinesis_stream" "events" {
  name        = "events"
  shard_count = 1
}

resource "aws_kinesis_firehose_delivery_stream" "archive" {
  name        = "events-archive"
  destination = "extended_s3"

  kinesis_source_configuration {
    kinesis_stream_arn = aws_kinesis_stream.events.arn
    role_arn           = aws_iam_role.events.arn
  }

  extended_s3_configuration {
    bucket_arn = aws_s3_bucket.archive.arn
    role_arn   = aws_iam_role.events.arn
  }
}

resource "aws_s3_bucket" "archive" {
  bucket = "example-events-archive"
}

resource "aws_iam_role" "events" {
  name = "events"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = ["firehose.amazonaws.com", "lambda.amazonaws.com"] }
    }]
  })
}

resource "aws_lambda_function" "consumer" {
  function_name = "events-${var.consumer}"
  role          = aws_iam_role.events.arn
  runtime       = "python3.12"
  handler       = "main.handler"
  s3_bucket     = "example-artifacts"
  s3_key        = "events/${var.consumer}.zip"
}

resource "aws_lambda_event_source_mapping" "consumer" {
  event_source_arn  = aws_kinesis_stream.events.arn
  function_name     = aws_lambda_function.consumer.arn
  starting_position = "LATEST"
}
