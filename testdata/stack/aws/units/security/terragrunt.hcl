terraform {
  source = "."
}

dependency "network" {
  config_path  = "../network"
  mock_outputs = { vpc_id = "vpc-mock" }
}

inputs = {
  vpc_id = dependency.network.outputs.vpc_id
}
