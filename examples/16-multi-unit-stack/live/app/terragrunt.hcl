terraform {
  source = "../../modules/app"
}

dependency "network" {
  config_path = "../network"
  mock_outputs = {
    vpc_id             = "vpc-mock"
    public_subnet_ids  = ["subnet-mock-1", "subnet-mock-2"]
    private_subnet_ids = ["subnet-mock-a", "subnet-mock-b"]
  }
}

dependency "database" {
  config_path  = "../database"
  mock_outputs = { endpoint = "orders.mock:5432" }
}

dependency "messaging" {
  config_path  = "../messaging"
  mock_outputs = { queue_url = "https://sqs.mock/shipments" }
}

inputs = {
  vpc_id             = dependency.network.outputs.vpc_id
  public_subnet_ids  = dependency.network.outputs.public_subnet_ids
  private_subnet_ids = dependency.network.outputs.private_subnet_ids

  # Two units in one input.
  settings = {
    DATABASE = dependency.database.outputs.endpoint
    QUEUE    = dependency.messaging.outputs.queue_url
  }
}
