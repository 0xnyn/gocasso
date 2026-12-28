terraform {
  source = "../../modules/network"
}

inputs = {
  zones = { a = "eu-west-1a", b = "eu-west-1b" }
}
