# Read by the tests of the integrations, with the plan next to it. The plan is
# written by hand, so that no test needs Terraform or a cloud account.
resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
}

resource "aws_subnet" "app" {
  vpc_id     = aws_vpc.main.id
  cidr_block = "10.0.1.0/24"
}

resource "aws_instance" "web" {
  ami           = "ami-00000000000000000"
  instance_type = "t3.micro"
  subnet_id     = aws_subnet.app.id
}

resource "aws_s3_bucket" "assets" {
  bucket = "example-assets"
}

resource "aws_lambda_function" "resize" {
  function_name = "resize"
  role          = "arn:aws:iam::000000000000:role/resize"
  s3_bucket     = aws_s3_bucket.assets.id
  s3_key        = "resize.zip"
  handler       = "index.handler"
  runtime       = "nodejs24.x"
}
