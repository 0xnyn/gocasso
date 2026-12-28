resource "null_resource" "dup" {
  triggers = { v = random_pet.x.id }
}
