# Included by app: a dependency and an input that are not in its own file.
dependency "store" {
  config_path = "../data-stores"
  mock_outputs = {
    endpoint = "mock-endpoint"
  }
}

inputs = {
  store_endpoint = dependency.store.outputs.endpoint
  name           = "replaced by the unit"
}
