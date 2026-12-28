include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../modules//data"
}

# No mock_outputs: this unit cannot be planned before network is deployed.
dependency "network" {
  config_path = "../network"
}

inputs = {
  vpc_id = dependency.network.outputs.vpc_id
}
