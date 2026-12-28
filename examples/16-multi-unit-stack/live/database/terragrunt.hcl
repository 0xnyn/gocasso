terraform {
  source = "../../modules/database"
}

dependency "network" {
  config_path = "../network"
  mock_outputs = {
    private_subnet_ids = ["subnet-mock-a", "subnet-mock-b"]
  }
}

inputs = {
  subnet_ids = dependency.network.outputs.private_subnet_ids
}
