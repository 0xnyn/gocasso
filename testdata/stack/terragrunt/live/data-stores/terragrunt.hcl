include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../modules//data"
}

dependency "network" {
  config_path = "../network"
  mock_outputs = {
    vpc_id = "mock-vpc"
  }
}

inputs = {
  vpc_id = dependency.network.outputs.vpc_id
}
