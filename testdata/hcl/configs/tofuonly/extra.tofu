resource "null_resource" "only_tofu" {
  triggers = { v = random_pet.k.id }
}
