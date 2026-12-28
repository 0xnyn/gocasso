terraform {
  required_providers {
    random = { source = "hashicorp/random" }
    null   = { source = "hashicorp/null" }
    local  = { source = "hashicorp/local" }
  }
}

variable "prefix" {
  type    = string
  default = "demo"
}

resource "random_pet" "base" {
  prefix = var.prefix
}

# count, literal index, splat
resource "random_id" "sub" {
  count       = 3
  byte_length = 4
  keepers     = { base = random_pet.base.id }
}

resource "null_resource" "first" {
  triggers = { id = random_id.sub[0].hex }
}

resource "null_resource" "all" {
  triggers = { ids = join(",", random_id.sub[*].hex) }
}

resource "null_resource" "paired" {
  count    = 3
  triggers = { id = random_id.sub[count.index].hex }
}

# awkward for_each keys: dots, slashes, brackets, quotes
resource "random_id" "keyed" {
  for_each    = toset(["a.b.c", "x/y/z", "br[0]ack", "qu\"ote", "module.m.aws_vpc.v", "back\\slash", "$${tpl}"])
  byte_length = 2
}

resource "null_resource" "keyed" {
  for_each = random_id.keyed
  triggers = { id = each.value.hex }
}

resource "null_resource" "one_key" {
  triggers = { id = random_id.keyed["a.b.c"].hex }
}

data "local_file" "in" {
  filename = "${path.module}/files/in.txt"
}

data "local_file" "late" {
  filename   = "${path.module}/files/in.txt"
  depends_on = [random_pet.base]
}

resource "local_file" "out" {
  filename = "${path.module}/files/out-${random_pet.base.id}.txt"
  content  = data.local_file.in.content
}

resource "null_resource" "via_data" {
  triggers = { c = data.local_file.late.content }
}

# redundant direct edge: transitive reduction candidate (redundant -> first -> sub -> base)
resource "null_resource" "redundant" {
  triggers = {
    a = null_resource.first.id
    b = random_pet.base.id
  }
}

resource "null_resource" "explicit" {
  depends_on = [null_resource.first, local_file.out]
}

resource "null_resource" "hyphen-ated" {
  triggers = { id = null_resource.explicit.id }
}

resource "null_resource" "zero" {
  count    = 0
  triggers = { id = random_pet.base.id }
}
