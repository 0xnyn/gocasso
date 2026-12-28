include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../modules//frontend"
}

dependency "app" {
  config_path = "../app"
  mock_outputs = {
    server_id = "mock-server"
    vpc_name  = "mock-vpc"
  }
}

# Only the order of runs.
dependencies {
  paths = ["../data-stores"]
}

inputs = {
  backend = dependency.app.outputs.server_id
  # app only passes this on: the resource is in network.
  network = dependency.app.outputs.vpc_name
}
