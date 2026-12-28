include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules//app"
}

dependency "network" {
  config_path = "../../network"

  mock_outputs = {
    aws_subnet_id = "mock-subnet"
  }
}

inputs = {
  subnet = dependency.network.outputs.aws_subnet_id
}
