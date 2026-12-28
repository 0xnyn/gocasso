terraform {
  backend "s3" {
    bucket = "gocasso-test-does-not-exist"
    key    = "late"
    region = "eu-west-1"
  }
}
