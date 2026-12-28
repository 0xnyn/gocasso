# Terragrunt copies all of the folder before the double slash and runs in the one
# after it. That copy has this folder, too, with the files that gocasso adds.
terraform {
  source = "../..//modules/app"
}
