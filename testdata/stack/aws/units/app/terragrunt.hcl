terraform {
  source = "."
}

dependency "network" {
  config_path  = "../network"
  mock_outputs = { public_subnet_id = "subnet-mock" }
}

dependency "security" {
  config_path  = "../security"
  mock_outputs = { web_id = "sg-mock" }
}

inputs = {
  subnet_id         = dependency.network.outputs.public_subnet_id
  security_group_id = dependency.security.outputs.web_id
}
