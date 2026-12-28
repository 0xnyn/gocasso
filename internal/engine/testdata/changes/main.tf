# The code for testdata/overlay/plans/mixed.json. The queue "retired", which that
# plan deletes, is not in it any more.
resource "aws_s3_bucket" "uploads" {
  bucket = "uploads"
}

resource "aws_iam_role" "lambda_role" {
  name = "lambda"
}

resource "aws_lambda_function" "image_processor" {
  function_name = "image-processor"
  role          = aws_iam_role.lambda_role.arn
}

resource "aws_lambda_permission" "allow_s3" {
  function_name = aws_lambda_function.image_processor.arn
  source_arn    = aws_s3_bucket.uploads.arn
}

resource "aws_s3_bucket_notification" "upload_notification" {
  bucket = aws_s3_bucket.uploads.id
  lambda_function {
    lambda_function_arn = aws_lambda_function.image_processor.arn
    events              = ["s3:ObjectCreated:*"]
  }
}
